import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { afterEach, describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { DISABLED_OPTIONS, configurationResponder, escapeItemSpec, findCSharpSources, isProjectLoadError, openCSharpProject, syntheticProject } = require("./lsp_mcp_csharp.cjs");
const { LspMcpUnavailableError } = require("./lsp_mcp_common.cjs");

const temps = [];
function tempDir() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-csharp-"));
  temps.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of temps.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

/** Fake Roslyn: requires no workspace folders, the configuration answers, and project/open. */
function fakeRoslyn() {
  const mode = process.env.FAKE_MODE;
  const separator = "\r\n\r\n";
  let buffer = Buffer.alloc(0);
  let answers;
  let project;
  const opened = [];
  const send = message => {
    const payload = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...message }));
    process.stdout.write(Buffer.concat([Buffer.from(`Content-Length: ${payload.length}${separator}`), payload]));
  };
  const sections = ["projects.dotnet_binary_log_path", "projects.dotnet_enable_automatic_restore", "projects.dotnet_load_on_demand", "projects.dotnet_enable_file_based_programs", "projects.dotnet_enable_file_based_programs_when_ambiguous"];
  function receive({ method, id, params, result }) {
    if (method === "initialize") {
      const safe = params.rootUri === null && params.workspaceFolders === null && params.capabilities.workspace.configuration === true;
      return send({ id, result: { capabilities: safe ? { workspaceSymbolProvider: true, referencesProvider: true } : {} } });
    }
    if (method === "initialized") {
      if (mode !== "no-config") send({ id: 900, method: "workspace/configuration", params: { items: sections.map(section => ({ section })) } });
      return;
    }
    if (id === 900 && !method) return (answers = result);
    if (method === "project/open") {
      project = answers ? params.projects : ["opened-before-configuration"];
      if (mode === "load-error") send({ method: "window/_roslyn_showToast", params: { messageType: 1, message: "There were problems loading project" } });
      return send({ method: "workspace/projectInitializationComplete" });
    }
    if (method === "textDocument/didOpen") return opened.push(params.textDocument.uri);
    if (method === "workspace/symbol")
      return send({ id, result: [{ name: JSON.stringify({ answers, project, opened }), kind: 12, location: { uri: "file:///workspace/A.cs", range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } } } }] });
    if (method === "shutdown") return send({ id, result: null });
    if (method === "exit") process.exit(0);
  }
  process.stdin.on("data", chunk => {
    buffer = Buffer.concat([buffer, chunk]);
    for (;;) {
      const end = buffer.indexOf(separator);
      if (end < 0) return;
      const length = Number(buffer.subarray(0, end).toString().split(":")[1]);
      const start = end + separator.length;
      if (buffer.length < start + length) return;
      receive(JSON.parse(buffer.subarray(start, start + length).toString("utf8")));
      buffer = buffer.subarray(start + length);
    }
  });
}

/** @param {string} mode */
function fakeDotnet(mode) {
  const root = tempDir();
  const server = path.join(root, "server.cjs");
  fs.writeFileSync(server, `process.env.FAKE_MODE = ${JSON.stringify(mode)};\n(${fakeRoslyn.toString()})();\n`);
  fs.writeFileSync(path.join(root, "dotnet"), `#!/bin/sh\nexec ${JSON.stringify(process.execPath)} "$1"\n`, { mode: 0o755 });
  return { root, server };
}

function workspace() {
  const dir = tempDir();
  for (const file of ["src/App/Program.cs", "src/Lib/Greeter.cs", "src/App/bin/Gen.cs", "obj/X.cs", ".hidden/H.cs", "node_modules/N.cs", "src/App/App.csproj"]) {
    fs.mkdirSync(path.dirname(path.join(dir, file)), { recursive: true });
    fs.writeFileSync(path.join(dir, file), "class C {}");
  }
  fs.symlinkSync(path.join(dir, "src/Lib/Greeter.cs"), path.join(dir, "src/Link.cs"));
  return dir;
}

describe("C# source-only project", () => {
  it("lists checkout C# files without build outputs, hidden or dependency trees, or links", () => {
    expect(findCSharpSources(workspace())).toEqual(["src/App/Program.cs", "src/Lib/Greeter.cs"]);
  });

  it("escapes MSBuild expansion and XML characters in item specs", () => {
    expect(escapeItemSpec(`/w/$(X)@(Y)%(Z)*?;'<&>".cs`)).toBe("/w/%24%28X%29%40%28Y%29%25%28Z%29%2A%3F%3B%27&lt;&amp;&gt;&quot;.cs");
  });

  it("generates a project that imports no checkout MSBuild files and removes analyzers", () => {
    const project = syntheticProject(["/workspace/A.cs"]);
    expect(project).toMatch(/^<Project>\n/);
    expect(project).toContain("<ImportDirectoryBuildProps>false</ImportDirectoryBuildProps>");
    expect(project).toContain("<ImportDirectoryBuildTargets>false</ImportDirectoryBuildTargets>");
    expect(project).toContain("<EnableDefaultItems>false</EnableDefaultItems>");
    expect(project).toContain('<Compile Include="/workspace/A.cs" />');
    expect(project).toContain('<Analyzer Remove="@(Analyzer)" />');
    expect(project).not.toMatch(/PackageReference|ProjectReference|Restore/);
  });
});

describe("C# configuration responder", () => {
  it("disables checkout-driven loading and resolves only after the project options are answered", async () => {
    const { onRequest, answered } = configurationResponder();
    let done = false;
    answered.then(() => (done = true));
    expect(onRequest("workspace/configuration", { items: [{ section: "dotnet.other" }] })).toEqual({ result: [null] });
    await Promise.resolve();
    expect(done).toBe(false);
    const items = [...DISABLED_OPTIONS, "projects.dotnet_binary_log_path"].map(section => ({ section }));
    expect(onRequest("workspace/configuration", { items })).toEqual({ result: [...DISABLED_OPTIONS.map(() => "false"), null] });
    await answered;
    expect(onRequest("client/registerCapability", {})).toEqual({ result: null });
    expect(onRequest("window/workDoneProgress/create", {})).toBeUndefined();
  });

  it("recognizes error-level load reports for the generated project only", () => {
    expect(isProjectLoadError("window/_roslyn_showToast", { messageType: 1 }, "/tmp/p.csproj")).toBe(true);
    expect(isProjectLoadError("window/_roslyn_showToast", { messageType: 2 }, "/tmp/p.csproj")).toBe(false);
    expect(isProjectLoadError("window/logMessage", { type: 1, message: "[project/open] Error while loading /tmp/p.csproj: boom" }, "/tmp/p.csproj")).toBe(true);
    expect(isProjectLoadError("window/logMessage", { type: 1, message: "unrelated" }, "/tmp/p.csproj")).toBe(false);
  });
});

describe("openCSharpProject", () => {
  it("opens only the generated project after the safety configuration and refuses other files", async () => {
    const ws = workspace();
    const scratch = tempDir();
    const { root, server } = fakeDotnet("ok");
    const { project, anchors } = await openCSharpProject(ws, root, server, scratch);
    try {
      expect(anchors).toEqual(["src/App/Program.cs"]);
      const projectFile = path.join(scratch, "csharp-project", "Workspace.csproj");
      expect(fs.readFileSync(projectFile, "utf8")).toContain(`<Compile Include="${path.join(ws, "src/Lib/Greeter.cs")}" />`);
      const inside = pathToFileURL(path.join(ws, "src/App/Program.cs")).href;
      project.open({ uri: inside, languageId: "csharp", text: "class P {}" });
      expect(() => project.open({ uri: pathToFileURL(path.join(ws, "obj/X.cs")).href, languageId: "csharp", text: "" })).toThrow(LspMcpUnavailableError);
      expect(() => project.change({ uri: "file:///outside/Y.cs", text: "" })).toThrow(LspMcpUnavailableError);
      const [symbol] = await project.workspaceSymbols("x");
      const seen = JSON.parse(symbol.name);
      expect(seen.answers).toEqual([null, "false", "false", "false", "false"]);
      expect(seen.project).toEqual([pathToFileURL(projectFile).href]);
      expect(seen.opened).toEqual([inside]);
    } finally {
      await project.close();
    }
  });

  it("fails closed when Roslyn reports a project load error", async () => {
    const { root, server } = fakeDotnet("load-error");
    await expect(openCSharpProject(workspace(), root, server, tempDir())).rejects.toThrow("could not load the source-only project");
  });
});
