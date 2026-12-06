// @ts-check

// Read-only LSP MCP backend for Java using the pinned Eclipse JDT Language Server.
// JDT LS imports one synthetic Eclipse project generated in scratch whose linked folders
// are the discovered source roots. The server's root is that scratch project, so it never
// scans repository build files or Eclipse metadata; build-tool importers, referenced
// libraries, annotation processing and builds stay disabled so no repository code runs.

const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");

const JAVA_ROOT = "/java";
const EXTENSIONS = Object.freeze({ ".java": "java" });
const MAX_WALK_ENTRIES = 50000;
const MAX_SOURCE_ROOTS = 64;
const PACKAGE_PREFIX_BYTES = 8 * 1024;
const HEAP_MB = 640;
const PROJECT_NAME = "gh-aw-java";
const CONFIG_PATTERN = /^config_linux(?:_arm)?$|^config_mac(?:_arm)?$/u;
const LAUNCHER_PATTERN = /^org\.eclipse\.equinox\.launcher_[0-9A-Za-z.\-_]+\.jar$/u;
const IDENTIFIER = /^[\p{L}_$][\p{L}\p{N}_$]*$/u;

/** @param {string} relative */
function isJavaCandidate(relative) {
  return relative.split("/").every(part => part && !part.startsWith(".") && !["node_modules", "vendor"].includes(part.toLowerCase()));
}

/** @param {string} toolRoot @param {string} name @param {RegExp} pattern */
function readPin(toolRoot, name, pattern) {
  const value = fs.readFileSync(path.join(toolRoot, name), "utf8").trim();
  if (!pattern.test(value)) throw new Error(`Invalid Java LSP ${name}`);
  return value;
}

/**
 * Build the trusted JVM command. Mutable OSGi and workspace state lives in a fresh scratch directory.
 * @param {string} toolRoot @param {string} scratch
 */
function javaCommand(toolRoot, scratch) {
  const config = readPin(toolRoot, "server-config", CONFIG_PATTERN);
  const launcher = readPin(toolRoot, "server-launcher", LAUNCHER_PATTERN);
  const state = fs.mkdtempSync(path.join(scratch, "jdtls-"));
  return {
    command: path.join(toolRoot, "jdk/bin/java"),
    args: [
      `-Xmx${HEAP_MB}m`,
      "-Xss1m",
      "-XX:MaxMetaspaceSize=320m",
      "-XX:ReservedCodeCacheSize=64m",
      "-XX:MaxDirectMemorySize=64m",
      "-XX:+UseSerialGC",
      "-XX:-UsePerfData",
      "-XX:TieredStopAtLevel=1",
      "-Djava.awt.headless=true",
      `-Djava.io.tmpdir=${state}`,
      `-Duser.home=${state}`,
      "-Dosgi.checkConfiguration=true",
      `-Dosgi.sharedConfiguration.area=${path.join(toolRoot, "server", config)}`,
      "-Dosgi.sharedConfiguration.area.readOnly=true",
      "-Dosgi.configuration.cascaded=true",
      "--add-modules=ALL-SYSTEM",
      "--add-opens=java.base/java.util=ALL-UNNAMED",
      "--add-opens=java.base/java.lang=ALL-UNNAMED",
      "-jar",
      path.join(toolRoot, "server/plugins", launcher),
      "-configuration",
      path.join(state, "configuration"),
      "-data",
      path.join(state, "workspace"),
    ],
    cwd: state,
    env: { HOME: state, TMPDIR: state, PATH: "/usr/bin:/bin", LANG: "C.UTF-8" },
  };
}

/**
 * JDT LS settings that keep analysis source-only. The import root is generated scratch,
 * and build-tool importers stay disabled even if that scratch ever contained build files.
 */
function javaSettings() {
  return {
    java: {
      autobuild: { enabled: false },
      maxConcurrentBuilds: 1,
      configuration: { updateBuildConfiguration: "disabled", checkProjectSettingsExclusions: false },
      import: {
        exclusions: ["**/node_modules/**", "**/.metadata/**"],
        generatesMetadataFilesAtProjectRoot: false,
        maven: { enabled: false, offline: { enabled: true } },
        gradle: { enabled: false, wrapper: { enabled: false }, offline: { enabled: true }, annotationProcessing: { enabled: false } },
      },
      project: { referencedLibraries: [] },
      maven: { downloadSources: false, updateSnapshots: false },
      eclipse: { downloadSources: false },
      jdt: { ls: { protobufSupport: { enabled: false }, androidSupport: { enabled: false }, aspectjSupport: { enabled: false }, javac: { enabled: false } } },
      references: { includeDecompiledSources: false },
      contentProvider: { preferred: null },
      executeCommand: { enabled: false },
      codeGeneration: {},
      symbols: { includeSourceMethodDeclarations: true },
      telemetry: { enabled: false },
    },
  };
}

/**
 * Read the package declaration from a bounded prefix without parsing repository code.
 * @param {string} absolute @returns {string | undefined}
 */
function packageOf(absolute) {
  let fd;
  try {
    fd = fs.openSync(absolute, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
    if (!fs.fstatSync(fd).isFile()) return undefined;
    const buffer = Buffer.alloc(PACKAGE_PREFIX_BYTES);
    const count = fs.readSync(fd, buffer, 0, buffer.length, 0);
    const text = buffer
      .toString("utf8", 0, count)
      .replace(/\/\*[\s\S]*?\*\//gu, " ")
      .replace(/\/\/[^\n]*/gu, " ");
    const match = /^\s*(?:@[\w.]+(?:\([^)]*\))?\s*)*package\s+([^;]+);/u.exec(text);
    if (!match) return "";
    const name = match[1].replace(/\s+/gu, "");
    return name.split(".").every(part => IDENTIFIER.test(part)) ? name : undefined;
  } catch {
    return undefined;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

/**
 * Walk the checkout breadth-first with bounds, infer source roots from package declarations,
 * and return non-nested roots with one anchor source each.
 * @param {string} workspace
 */
function findSourceRoots(workspace) {
  /** @type {Map<string, string>} */
  const roots = new Map();
  const queue = [""];
  let seen = 0;
  while (queue.length && seen < MAX_WALK_ENTRIES) {
    const dir = queue.shift() ?? "";
    let entries;
    try {
      entries = fs.readdirSync(path.join(workspace, dir), { withFileTypes: true });
    } catch {
      continue;
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES) break;
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isJavaCandidate(relative)) continue;
      if (entry.isDirectory()) {
        queue.push(relative);
        continue;
      }
      if (!entry.isFile() || !entry.name.endsWith(".java") || entry.name === "module-info.java" || entry.name === "package-info.java") continue;
      const name = packageOf(path.join(workspace, relative));
      if (name === undefined) continue;
      const packageDir = name ? name.split(".").join("/") : "";
      if (packageDir ? dir !== packageDir && !dir.endsWith(`/${packageDir}`) : false) continue;
      const root = packageDir ? dir.slice(0, dir.length - packageDir.length).replace(/\/$/u, "") : dir;
      if (!roots.has(root)) roots.set(root, relative);
    }
  }
  // JDT rejects nested source folders; keep the outermost root, then the earliest found.
  const depth = (/** @type {string} */ root) => (root ? root.split("/").length : 0);
  const ordered = [...roots].sort(([a], [b]) => depth(a) - depth(b));
  /** @type {{root: string, anchor: string}[]} */
  const kept = [];
  for (const [root, anchor] of ordered) {
    if (kept.some(({ root: outer }) => outer === "" || root.startsWith(`${outer}/`))) continue;
    kept.push({ root, anchor });
    if (kept.length >= MAX_SOURCE_ROOTS) break;
  }
  return kept;
}

/** @param {string} state */
function removeState(state) {
  fs.rmSync(state, { recursive: true, force: true, maxRetries: 3 });
}

// A cold JVM and JDT LS start can exceed the default 5 s request budget.
const DOCUMENT_TIMEOUT_MS = 25000;

/** Collect symbols for one snapshot document with no access to repository files. */
async function documentSymbols(/** @type {{path: string, languageId: string, text: string}} */ source, scratch = "/tmp", toolRoot = JAVA_ROOT) {
  const { command, args, cwd, env } = javaCommand(toolRoot, scratch);
  try {
    // A fresh directory per document so the server cannot resolve sibling repository files.
    const virtual = fs.mkdtempSync(path.join(cwd, "src-"));
    // Without a root URI JDT LS imports from its data directory, so the project goes there.
    writeProject(path.join(cwd, "workspace", PROJECT_NAME), virtual, [{ root: "" }]);
    return await collectLspDocumentSymbols({
      command,
      args,
      cwd,
      env,
      uri: pathToFileURL(path.join(virtual, `D${randomUUID().replace(/-/gu, "")}.java`)).href,
      languageId: "java",
      text: source.text,
      initializationOptions: { settings: javaSettings() },
      timeoutMs: DOCUMENT_TIMEOUT_MS,
    });
  } finally {
    removeState(cwd);
  }
}

/** @param {string} value */
function xml(value) {
  return value.replace(/[&<>"']/gu, c => `&#${c.charCodeAt(0)};`);
}

/**
 * Write a source-only Eclipse project into scratch. Linked folders expose only the source
 * roots; the classpath holds those roots and the pinned JRE, with APT disabled.
 * @param {string} directory @param {string} workspace @param {{root: string}[]} roots
 */
function writeProject(directory, workspace, roots) {
  fs.mkdirSync(path.join(directory, ".settings"), { recursive: true });
  const links = roots.map(({ root }, index) => `<link><name>r${index}</name><type>2</type><location>${xml(path.join(workspace, root))}</location></link>`);
  fs.writeFileSync(
    path.join(directory, ".project"),
    `<?xml version="1.0" encoding="UTF-8"?>\n<projectDescription><name>${PROJECT_NAME}</name><comment></comment><projects></projects><buildSpec></buildSpec><natures><nature>org.eclipse.jdt.core.javanature</nature></natures><linkedResources>${links.join("")}</linkedResources></projectDescription>\n`
  );
  const sources = roots.map((_, index) => `<classpathentry kind="src" path="r${index}"/>`);
  fs.writeFileSync(
    path.join(directory, ".classpath"),
    `<?xml version="1.0" encoding="UTF-8"?>\n<classpath>${sources.join("")}<classpathentry kind="con" path="org.eclipse.jdt.launching.JRE_CONTAINER"/><classpathentry kind="output" path="bin"/></classpath>\n`
  );
  fs.writeFileSync(path.join(directory, ".settings/org.eclipse.jdt.core.prefs"), "eclipse.preferences.version=1\norg.eclipse.jdt.core.compiler.processAnnotations=disabled\n");
  fs.writeFileSync(path.join(directory, ".settings/org.eclipse.jdt.apt.core.prefs"), "eclipse.preferences.version=1\norg.eclipse.jdt.apt.aptEnabled=false\n");
}

/**
 * Open the live checkout through a generated scratch project linking its source roots.
 * @param {string} workspace @param {string} [scratch] @param {string} [toolRoot]
 */
async function openProject(workspace, scratch = "/tmp", toolRoot = JAVA_ROOT) {
  const roots = findSourceRoots(workspace);
  if (!roots.length) throw new Error("No Java sources in the workspace");
  const { command, args, cwd, env } = javaCommand(toolRoot, scratch);
  /** @type {Awaited<ReturnType<typeof openLspProject>>} */
  let opened;
  try {
    const directory = path.join(cwd, PROJECT_NAME);
    writeProject(directory, workspace, roots);
    opened = await openLspProject({
      command,
      args,
      cwd,
      env,
      rootUri: pathToFileURL(directory).href,
      initializationOptions: { settings: javaSettings(), bundles: [], extendedClientCapabilities: {} },
    });
  } catch (error) {
    removeState(cwd);
    throw error;
  }
  const close = opened.close;
  const project = {
    ...opened,
    close: async () => {
      try {
        await close();
      } finally {
        removeState(cwd);
      }
    },
  };
  // One project indexes every source root, so a single anchor covers workspace queries.
  return { project, anchors: [roots[0].anchor] };
}

const backend = Object.freeze({ name: "java", extensions: EXTENSIONS, documentSymbols, openProject });

module.exports = { backend, findSourceRoots, javaCommand, javaSettings, packageOf, writeProject };
