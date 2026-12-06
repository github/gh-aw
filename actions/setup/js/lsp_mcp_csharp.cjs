// @ts-check

/**
 * C# backend for the read-only LSP MCP server, using pinned Roslyn and .NET SDK mounts.
 * Repository project files are never loaded: workspace queries use a generated source-only project
 * over checkout `.cs` files against the .NET base library only. Repository MSBuild files, restore,
 * analyzers, source generators, and `.editorconfig` are ignored, so package types and generated code
 * are not resolved, duplicate type names across projects can conflict, and at most 5,000 files are
 * included. A project load error makes C# unavailable rather than returning partial results.
 */

const fs = require("node:fs");
const path = require("node:path");
const { fileURLToPath, pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { LspMcpUnavailableError, isRecord, isSourcePath } = require("./lsp_mcp_common.cjs");

const DOTNET_ROOT = "/dotnet";
const ROSLYN = "/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll";
const TARGET_FRAMEWORK = "net10.0";
const EXTENSIONS = { ".cs": "csharp" };
const MAX_SOURCE_FILES = 5000;
const MAX_WALK_ENTRIES = 50000;
const CONFIGURATION_WAIT_MS = 15000;
// Cold .NET startup can exceed the default single-document budget.
const DOCUMENT_TIMEOUT_MS = 30000;
const PROJECT_LOAD_WAIT_MS = 120000;
const EXCLUDED_DIRS = new Set(["bin", "obj", "artifacts"]);
const NOT_IN_PROJECT = "C# file is not part of the generated source-only project";
const CONFIGURATION_UNANSWERED = "C# language server did not request its safety configuration";
const PROJECT_LOAD_ERROR = "C# language server could not load the source-only project";
const PROJECT_LOAD_FAILED = "C# language server did not finish loading the source-only project";

/**
 * Roslyn options that would let the checkout drive project discovery, restore, or builds. Each is
 * answered "false" so none falls back to its enabled default. The `projects.*` gates must be
 * requested before any document is opened; other names are answered when the server asks.
 */
const REQUIRED_DISABLED_OPTIONS = ["projects.dotnet_load_on_demand", "projects.dotnet_enable_file_based_programs", "projects.dotnet_enable_automatic_restore"];
const DISABLED_OPTIONS = [...REQUIRED_DISABLED_OPTIONS, "projects.dotnet_enable_file_based_programs_when_ambiguous", "file_based_apps.dotnet_enable_automatic_discovery"];

/**
 * Keep the .NET host and the MSBuild build host offline, in scratch, and off the checkout.
 * @param {string} dotnetRoot @param {string} scratch
 */
function dotnetEnv(dotnetRoot, scratch) {
  return {
    HOME: scratch,
    TMPDIR: scratch,
    DOTNET_CLI_HOME: scratch,
    NUGET_PACKAGES: `${scratch}/nuget`,
    PATH: `${dotnetRoot}:/usr/bin:/bin`,
    DOTNET_ROOT: dotnetRoot,
    DOTNET_MULTILEVEL_LOOKUP: "0",
    DOTNET_CLI_TELEMETRY_OPTOUT: "1",
    DOTNET_NOLOGO: "1",
    DOTNET_SKIP_FIRST_TIME_EXPERIENCE: "1",
    DOTNET_SYSTEM_GLOBALIZATION_INVARIANT: "1",
    DOTNET_gcServer: "0",
    MSBUILDDISABLENODEREUSE: "1",
  };
}

/**
 * Answer Roslyn's `workspace/configuration` requests, disabling checkout-driven project loading.
 * `answered` resolves once a request covering every required option has been answered.
 */
function configurationResponder() {
  /** @type {() => void} */
  let resolve = () => {};
  /** @type {Promise<void>} */
  const answered = new Promise(done => (resolve = done));
  /** @type {import("./lsp_client.cjs").RequestResponder} */
  const onRequest = (method, params) => {
    // Registrations carry no options; accepting them keeps the server from logging failures.
    if (method === "client/registerCapability") return { result: null };
    if (method !== "workspace/configuration" || !isRecord(params) || !Array.isArray(params.items)) return undefined;
    const sections = params.items.map(item => (isRecord(item) && typeof item.section === "string" ? item.section : ""));
    if (REQUIRED_DISABLED_OPTIONS.every(option => sections.includes(option))) resolve();
    return { result: sections.map(section => (DISABLED_OPTIONS.includes(section) ? "false" : null)) };
  };
  return { onRequest, answered };
}

/** @param {Promise<unknown>} promise @param {number} waitMs @param {string} message */
async function within(promise, waitMs, message) {
  /** @type {ReturnType<typeof setTimeout> | undefined} */
  let timer;
  const timeout = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new LspMcpUnavailableError(message)), waitMs);
  });
  try {
    await Promise.race([promise, timeout]);
  } finally {
    clearTimeout(timer);
  }
}

/** @param {string} dotnetRoot @param {string} roslyn @param {string} scratch */
function launchOptions(dotnetRoot, roslyn, scratch) {
  return {
    command: `${dotnetRoot}/dotnet`,
    // Never pass --extension or a pipe/daemon mode: only the trusted server assembly runs.
    args: [roslyn, "--stdio", "--logLevel", "Warning", "--telemetryLevel", "off", "--extensionLogDirectory", `${scratch}/logs`],
    cwd: scratch,
    env: dotnetEnv(dotnetRoot, scratch),
    workspaceCapabilities: { configuration: true },
  };
}

/** @param {import("./lsp_mcp_common.cjs").Source} source */
async function documentSymbols(source, dotnetRoot = DOTNET_ROOT, roslyn = ROSLYN, scratch = "/tmp") {
  const config = configurationResponder();
  // A path that does not exist is a miscellaneous file with standard references, so no build runs.
  const uri = pathToFileURL(path.join(scratch, "csharp-document", "Document.cs")).href;
  return collectLspDocumentSymbols({
    ...launchOptions(dotnetRoot, roslyn, scratch),
    uri,
    languageId: "csharp",
    text: source.text,
    onRequest: config.onRequest,
    beforeOpen: () => within(config.answered, CONFIGURATION_WAIT_MS, CONFIGURATION_UNANSWERED),
    timeoutMs: DOCUMENT_TIMEOUT_MS,
  });
}

/**
 * Session hooks for one isolated structural-diff document. The document is a miscellaneous file
 * outside any project, and it is opened only after the safety configuration has been answered, so
 * agent-written file-based program directives cannot trigger a build or restore.
 * @param {number} timeoutMs
 */
function structuralSession(timeoutMs) {
  const config = configurationResponder();
  return {
    workspaceCapabilities: { configuration: true },
    onRequest: config.onRequest,
    beforeOpen: () => within(config.answered, Math.min(CONFIGURATION_WAIT_MS, timeoutMs), CONFIGURATION_UNANSWERED),
  };
}

/**
 * List checkout C# files in a bounded, sorted, breadth-first walk without following links.
 * @param {string} workspace
 */
function findCSharpSources(workspace) {
  /** @type {string[]} */
  const sources = [];
  const queue = [""];
  let seen = 0;
  while (queue.length && seen < MAX_WALK_ENTRIES && sources.length < MAX_SOURCE_FILES) {
    const dir = queue.shift() ?? "";
    let entries;
    try {
      entries = fs.readdirSync(path.join(workspace, dir), { withFileTypes: true });
    } catch {
      continue;
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES || sources.length >= MAX_SOURCE_FILES) break;
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) {
        if (!EXCLUDED_DIRS.has(entry.name.toLowerCase())) queue.push(relative);
      } else if (entry.isFile() && relative.toLowerCase().endsWith(".cs")) sources.push(relative);
    }
  }
  return sources;
}

/**
 * Escape a literal path for an MSBuild item spec, then for XML, so no wildcard, property,
 * item, or metadata expansion can occur.
 * @param {string} value
 */
function escapeItemSpec(value) {
  const msbuild = value.replace(/[%*?@$();']/gu, char => `%${char.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0")}`);
  return msbuild.replace(/&/gu, "&amp;").replace(/</gu, "&lt;").replace(/>/gu, "&gt;").replace(/"/gu, "&quot;");
}

/**
 * Build a trusted, source-only project. It imports no checkout MSBuild files, runs no restore,
 * and removes every analyzer and source generator, so the design-time build only resolves
 * framework reference assemblies.
 * @param {string[]} files absolute paths
 */
function syntheticProject(files) {
  const compile = files.map(file => `    <Compile Include="${escapeItemSpec(file)}" />`).join("\n");
  return `<Project>
  <PropertyGroup>
    <ImportDirectoryBuildProps>false</ImportDirectoryBuildProps>
    <ImportDirectoryBuildTargets>false</ImportDirectoryBuildTargets>
    <ImportDirectoryPackagesProps>false</ImportDirectoryPackagesProps>
    <ManagePackageVersionsCentrally>false</ManagePackageVersionsCentrally>
  </PropertyGroup>
  <Import Project="Sdk.props" Sdk="Microsoft.NET.Sdk" />
  <PropertyGroup>
    <TargetFramework>${TARGET_FRAMEWORK}</TargetFramework>
    <OutputType>Library</OutputType>
    <EnableDefaultItems>false</EnableDefaultItems>
    <ImplicitUsings>enable</ImplicitUsings>
    <Nullable>enable</Nullable>
    <LangVersion>latest</LangVersion>
    <AllowUnsafeBlocks>true</AllowUnsafeBlocks>
    <EnableNETAnalyzers>false</EnableNETAnalyzers>
    <RunAnalyzers>false</RunAnalyzers>
    <DiscoverEditorConfigFiles>false</DiscoverEditorConfigFiles>
    <GenerateAssemblyInfo>false</GenerateAssemblyInfo>
    <GenerateTargetFrameworkAttribute>false</GenerateTargetFrameworkAttribute>
  </PropertyGroup>
  <ItemGroup>
${compile}
  </ItemGroup>
  <Import Project="Sdk.targets" Sdk="Microsoft.NET.Sdk" />
  <Target Name="_GhAwRemoveAnalyzers" AfterTargets="ResolveTargetingPackAssets" BeforeTargets="CoreCompile">
    <ItemGroup>
      <Analyzer Remove="@(Analyzer)" />
    </ItemGroup>
  </Target>
</Project>
`;
}

/**
 * Recognize Roslyn's error-level project load reports for the generated project.
 * @param {string} method @param {unknown} params @param {string} projectFile
 */
function isProjectLoadError(method, params, projectFile) {
  if (!isRecord(params)) return false;
  if (method === "window/_roslyn_showToast") return params.messageType === 1;
  return method === "window/logMessage" && params.type === 1 && typeof params.message === "string" && params.message.includes(`Error while loading ${projectFile}`);
}

/** @param {string} uri */
function pathOfUri(uri) {
  try {
    return fileURLToPath(uri);
  } catch {
    return undefined;
  }
}

/**
 * Open the live checkout through a generated source-only project. Roslyn gets no workspace
 * folders, so it cannot discover checkout projects or file-based programs, and documents outside
 * the generated project are refused before reaching the server.
 * @param {string} workspace
 */
async function openCSharpProject(workspace, dotnetRoot = DOTNET_ROOT, roslyn = ROSLYN, scratch = "/tmp") {
  const sources = findCSharpSources(workspace);
  if (!sources.length) throw new Error("No C# sources in the workspace");
  const files = sources.map(relative => path.join(workspace, relative));
  const included = new Set(files);
  const projectDir = path.join(scratch, "csharp-project");
  const projectFile = path.join(projectDir, "Workspace.csproj");
  try {
    fs.mkdirSync(projectDir, { recursive: true });
    fs.writeFileSync(projectFile, syntheticProject(files));
  } catch (error) {
    throw new Error(`Could not write the generated C# project: ${error instanceof Error ? error.message : String(error)}`, { cause: error });
  }

  const config = configurationResponder();
  let opening = false;
  /** @type {() => void} */
  let loaded = () => {};
  /** @type {(error: Error) => void} */
  let failed = () => {};
  /** @type {Promise<void>} */
  const loadedPromise = new Promise((resolve, reject) => {
    loaded = resolve;
    failed = reject;
  });
  const project = await openLspProject({
    ...launchOptions(dotnetRoot, roslyn, scratch),
    rootUri: null,
    workspaceFolders: null,
    onRequest: config.onRequest,
    onNotification: (method, params) => {
      if (!opening) return;
      if (method === "workspace/projectInitializationComplete") loaded();
      // Roslyn still reports completion after a failed load; an empty project must not look healthy.
      else if (isProjectLoadError(method, params, projectFile)) failed(new LspMcpUnavailableError(PROJECT_LOAD_ERROR));
    },
    afterInitialize: async notify => {
      await within(config.answered, CONFIGURATION_WAIT_MS, CONFIGURATION_UNANSWERED);
      opening = true;
      notify("project/open", { projects: [pathToFileURL(projectFile).href] });
      await within(loadedPromise, PROJECT_LOAD_WAIT_MS, PROJECT_LOAD_FAILED);
    },
  });
  /** @param {string} uri */
  const guard = uri => {
    const file = pathOfUri(uri);
    if (!file || !included.has(file)) throw new LspMcpUnavailableError(NOT_IN_PROJECT);
  };
  const { open, change } = project;
  project.open = document => {
    guard(document.uri);
    open(document);
  };
  project.change = document => {
    guard(document.uri);
    change(document);
  };
  return { project, anchors: [sources[0]] };
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "csharp",
  extensions: EXTENSIONS,
  documentSymbols: source => documentSymbols(source),
  openProject: workspace => openCSharpProject(workspace),
  // openCSharpProject returns only after Roslyn reports project initialization complete;
  // Roslyn uses pull diagnostics, so published diagnostics are no readiness signal.
  ready: () => Promise.resolve(true),
};

module.exports = { DISABLED_OPTIONS, REQUIRED_DISABLED_OPTIONS, backend, configurationResponder, documentSymbols, dotnetEnv, escapeItemSpec, findCSharpSources, isProjectLoadError, openCSharpProject, structuralSession, syntheticProject };
