import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { expect, it, vi } from "vitest";

const require = createRequire(import.meta.url);
const { backend, documentSymbols, findPythonAnchor, openProject } = require("./lsp_mcp_python.cjs");
const guard = require.resolve("./lsp_mcp_python_guard.cjs");
const server = process.env.GH_AW_TEST_PYRIGHT_LSP;

async function withWorkspace(run) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-python-"));
  const workspace = path.join(root, "workspace");
  const scratch = path.join(root, "scratch space");
  fs.mkdirSync(workspace);
  fs.mkdirSync(scratch);
  try {
    return await run({ root, workspace, scratch });
  } finally {
    fs.rmSync(root, { force: true, recursive: true });
  }
}

it("selects only bounded, non-hidden Python sources without following links", async () => {
  await withWorkspace(async ({ root, workspace }) => {
    fs.mkdirSync(path.join(workspace, "vendor"));
    fs.mkdirSync(path.join(workspace, "node_modules"));
    fs.writeFileSync(path.join(workspace, "vendor", "vendored.py"), "x = 1\n");
    fs.writeFileSync(path.join(workspace, "node_modules", "dependency.py"), "x = 1\n");
    fs.writeFileSync(path.join(workspace, ".hidden.py"), "x = 1\n");
    fs.writeFileSync(path.join(workspace, "large.py"), "x".repeat(1024 * 1024 + 1));
    fs.writeFileSync(path.join(workspace, "binary.py"), Buffer.from([0xff]));
    fs.writeFileSync(path.join(root, "outside.py"), "x = 1\n");
    fs.symlinkSync(path.join(root, "outside.py"), path.join(workspace, "link.py"));
    expect(findPythonAnchor(workspace)).toBeUndefined();
    fs.mkdirSync(path.join(workspace, "src"));
    fs.writeFileSync(path.join(workspace, "src", "types.pyi"), "def greet() -> str: ...\n");
    expect(findPythonAnchor(workspace)).toBe("src/types.pyi");
  });
});

it("reports an exhausted workspace source read budget", async () => {
  await withWorkspace(async ({ workspace }) => {
    const invalid = Buffer.alloc(1024 * 1024, 0x78);
    invalid[invalid.length - 1] = 0;
    for (let index = 0; index < 8; index++) fs.writeFileSync(path.join(workspace, `${index}.py`), invalid);
    fs.writeFileSync(path.join(workspace, "z.py"), "x = 1\n");
    expect(() => findPythonAnchor(workspace)).toThrow("exceeded its read budget");
  });
});

it("blocks subprocesses in the Pyright process and its workers", async () => {
  await withWorkspace(async ({ root }) => {
    const spacedGuard = path.join(root, "guard with spaces.cjs");
    const marker = path.join(root, "executed");
    fs.copyFileSync(guard, spacedGuard);
    const probe = `
      const child = require("node:child_process");
      const { Worker } = require("node:worker_threads");
      const payload = ${JSON.stringify(`require("node:fs").writeFileSync(${JSON.stringify(marker)}, "executed")`)};
      const checks = {
        exec: () => child.exec("true"),
        execFile: () => child.execFile(process.execPath, ["-e", payload]),
        execFileSync: () => child.execFileSync(process.execPath, ["-e", payload]),
        execSync: () => child.execSync("true"),
        fork: () => child.fork("unused.js"),
        spawn: () => child.spawn(process.execPath, ["-e", payload]),
        spawnSync: () => child.spawnSync(process.execPath, ["-e", payload]),
        childProcess: () => new child.ChildProcess().spawn({ file: process.execPath, args: [process.execPath, "-e", payload] }),
      };
      const blocked = Object.fromEntries(Object.entries(checks).map(([name, run]) => {
        try { run(); return [name, false]; } catch (error) { return [name, error.code === "EPERM"]; }
      }));
      const worker = new Worker(\`
        const { parentPort, workerData } = require("node:worker_threads");
        try {
          require("node:child_process").execFileSync(process.execPath, ["-e", workerData]);
          parentPort.postMessage(false);
        } catch (error) { parentPort.postMessage(error.code === "EPERM"); }
      \`, { eval: true, workerData: payload });
      worker.on("message", value => console.log(JSON.stringify({ blocked, worker: value })));
    `;
    const result = JSON.parse(execFileSync(process.execPath, ["-e", probe], { env: { ...process.env, NODE_OPTIONS: `--require=${JSON.stringify(spacedGuard)}` }, encoding: "utf8", timeout: 5000 }));
    expect(result).toEqual({
      blocked: { exec: true, execFile: true, execFileSync: true, execSync: true, fork: true, spawn: true, spawnSync: true, childProcess: true },
      worker: true,
    });
    expect(fs.existsSync(marker)).toBe(false);
  });
});

it("preloads the subprocess guard when launching a backend", async () => {
  await withWorkspace(async ({ root, scratch }) => {
    const marker = path.join(root, "executed");
    const executable = path.join(root, "untrusted-server.cjs");
    const payload = `require("node:fs").writeFileSync(${JSON.stringify(marker)}, "executed")`;
    fs.writeFileSync(executable, `require("node:child_process").spawnSync(process.execPath, ["-e", ${JSON.stringify(payload)}]);`);
    await expect(documentSymbols({ path: "test.py", languageId: "python", text: "pass\n" }, scratch, executable)).rejects.toThrow();
    expect(fs.existsSync(marker)).toBe(false);
  });
});

it.skipIf(!server)(
  "collects Python and stub document symbols with the pinned Pyright server",
  async () => {
    await withWorkspace(async ({ scratch }) => {
      expect(JSON.parse(fs.readFileSync(path.join(path.dirname(fs.realpathSync(server)), "package.json"), "utf8")).version).toBe("1.1.399");
      for (const [extension, body] of [
        [".py", "class Greeter:\n    def greet(self, name: str) -> str:\n        return name\n"],
        [".pyi", "class Greeter:\n    def greet(self, name: str) -> str: ...\n"],
      ]) {
        const symbols = await documentSymbols({ path: `src/api${extension}`, languageId: "python", text: body }, scratch, server);
        expect(symbols).toMatchObject([{ name: "Greeter", children: [{ name: "greet" }] }]);
      }
    });
  },
  30000
);

it.skipIf(!server)(
  "finds live cross-file Python symbols and references without running checkout code",
  async () => {
    await withWorkspace(async ({ root, workspace, scratch }) => {
      const marker = path.join(root, "executed");
      const packageDir = path.join(workspace, "pkg");
      const fakeEnv = path.join(workspace, "environments", "fake", "bin");
      const sitePackages = path.join(workspace, "environments", "fake", "lib", "python3.12", "site-packages");
      fs.mkdirSync(packageDir);
      fs.mkdirSync(fakeEnv, { recursive: true });
      fs.mkdirSync(sitePackages, { recursive: true });
      fs.writeFileSync(path.join(fakeEnv, "python"), `#!/bin/sh\nprintf executed > ${JSON.stringify(marker)}\n`, { mode: 0o755 });
      fs.writeFileSync(path.join(sitePackages, "unsafe.pth"), `import pathlib; pathlib.Path(${JSON.stringify(marker)}).write_text("executed")\n`);
      fs.writeFileSync(path.join(workspace, "pyrightconfig.json"), JSON.stringify({ include: ["."], venvPath: "environments", venv: "fake", pythonPath: path.join(fakeEnv, "python") }));
      const source = `class Greeter:\n    def greet(self, name: str) -> str:\n        return name\n\nopen(${JSON.stringify(marker)}, "w").write("executed")\n`;
      fs.writeFileSync(path.join(packageDir, "__init__.py"), "");
      fs.writeFileSync(path.join(packageDir, "api.py"), source);
      fs.writeFileSync(path.join(packageDir, "usage.py"), 'from pkg.api import Greeter\ninstance = Greeter()\ninstance.greet("Ada")\n');
      const unsafeLoader = path.join(workspace, "unsafe-loader.cjs");
      fs.writeFileSync(unsafeLoader, `require("node:fs").writeFileSync(${JSON.stringify(marker)}, "executed")`);
      vi.stubEnv("NODE_OPTIONS", `--require=${JSON.stringify(unsafeLoader)}`);
      vi.stubEnv("PATH", fakeEnv);
      vi.stubEnv("PYTHONPATH", workspace);

      let state;
      try {
        state = await openProject(workspace, scratch, server);
        expect(state.anchors).toEqual(["pkg/__init__.py"]);
        const anchor = state.anchors[0];
        const anchorUri = pathToFileURL(path.join(workspace, anchor)).href;
        state.project.open({ uri: anchorUri, languageId: "python", text: fs.readFileSync(path.join(workspace, anchor), "utf8") });
        expect(await state.project.analyzed(anchorUri, 5000)).toBe(true);

        const found = (await state.project.workspaceSymbols("greet")).find(symbol => symbol.name === "greet");
        expect(found).toMatchObject({
          kind: 6,
          location: { uri: pathToFileURL(path.join(packageDir, "api.py")).href, range: { start: { line: 1, character: 8 }, end: { line: 1, character: 13 } } },
        });
        const references = await state.project.references(found.location.uri, found.location.range.start);
        expect(references).toEqual([{ uri: pathToFileURL(path.join(packageDir, "usage.py")).href, range: { start: { line: 2, character: 9 }, end: { line: 2, character: 14 } } }]);
        const usage = 'from pkg.api import Greeter\ninstance = Greeter()\ninstance.greet("Ada")\ninstance.greet("Grace")\n';
        const usageUri = pathToFileURL(path.join(packageDir, "usage.py")).href;
        fs.writeFileSync(path.join(packageDir, "usage.py"), usage);
        state.project.open({ uri: usageUri, languageId: "python", text: usage });
        expect(await state.project.analyzed(usageUri, 5000)).toBe(true);
        expect(await state.project.references(found.location.uri, found.location.range.start)).toEqual([
          { uri: usageUri, range: { start: { line: 2, character: 9 }, end: { line: 2, character: 14 } } },
          { uri: usageUri, range: { start: { line: 3, character: 9 }, end: { line: 3, character: 14 } } },
        ]);
        expect(fs.existsSync(marker)).toBe(false);
      } finally {
        try {
          await state?.project.close();
        } finally {
          vi.unstubAllEnvs();
        }
      }
    });
  },
  30000
);

it.skipIf(!server)(
  "finds references to a live Python stub",
  async () => {
    await withWorkspace(async ({ workspace, scratch }) => {
      const stub = "def greet(name: str) -> str: ...\n";
      fs.writeFileSync(path.join(workspace, "api.pyi"), stub);
      fs.writeFileSync(path.join(workspace, "usage.py"), 'from api import greet\nresult = greet("Ada")\n');
      const { project, anchors } = await openProject(workspace, scratch, server);
      try {
        expect(anchors).toEqual(["api.pyi"]);
        const uri = pathToFileURL(path.join(workspace, "api.pyi")).href;
        project.open({ uri, languageId: "python", text: stub });
        expect(await project.analyzed(uri, 5000)).toBe(true);
        const found = (await project.workspaceSymbols("greet")).find(symbol => symbol.name === "greet" && symbol.location.uri === uri);
        expect(found).toBeDefined();
        expect(await project.references(uri, found.location.range.start)).toContainEqual({
          uri: pathToFileURL(path.join(workspace, "usage.py")).href,
          range: { start: { line: 1, character: 9 }, end: { line: 1, character: 14 } },
        });
      } finally {
        await project.close();
      }
    });
  },
  30000
);

it("exposes the shared Python backend contract", () => {
  expect(backend).toMatchObject({
    name: "python",
    extensions: { ".py": "python", ".pyi": "python" },
    documentSymbols: expect.any(Function),
    openProject: expect.any(Function),
  });
});
