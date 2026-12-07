// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { isRecord, LspMcpUnavailableError } = require("./lsp_mcp_common.cjs");

const MAX_ENTRIES = 50000;
const MAX_FILES = 2000;
const MAX_FILE_BYTES = 1024 * 1024;
const MAX_BYTES = 8 * 1024 * 1024;
const MAX_CRATES = 8;
const EXCLUDED_DIRS = new Set(["node_modules", "vendor", "target"]);
const INDEX_WAIT_MS = 20000;

/**
 * Build a bounded source-only project without reading Cargo or rust-analyzer configuration.
 * Exclude every non-source file, including per-crate rust-analyzer.toml overrides.
 * @param {string} workspace
 */
function rustProjectLayout(workspace) {
  const root = fs.realpathSync(workspace);
  if (root !== path.resolve(workspace)) throw new Error("Rust workspace must not contain symlink components");
  /** @type {string[]} */
  const files = [];
  /** @type {Map<string, string>} */
  const versions = new Map();
  /** @type {string[]} */
  const exclude = [];
  const queue = [""];
  let entriesSeen = 0;
  let bytes = 0;
  while (queue.length) {
    const dir = queue.shift() ?? "";
    exclude.push(path.join(root, dir, "rust-analyzer.toml"));
    const entries = fs.readdirSync(path.join(root, dir), { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name, "en"));
    for (const entry of entries) {
      if (++entriesSeen > MAX_ENTRIES) throw new Error("Rust workspace exceeds the directory-entry limit");
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      const absolute = path.join(root, relative);
      if (entry.name.startsWith(".") || EXCLUDED_DIRS.has(entry.name.toLowerCase()) || /[\x00-\x1f\x7f\\:]/u.test(relative) || relative.length > 512 || entry.isSymbolicLink()) {
        exclude.push(absolute);
      } else if (entry.isDirectory()) {
        queue.push(relative);
      } else if (entry.isFile() && entry.name.endsWith(".rs")) {
        const stat = fs.lstatSync(absolute);
        if (!stat.isFile() || stat.size > MAX_FILE_BYTES) throw new Error("Rust source exceeds the file-size limit");
        bytes += stat.size;
        files.push(relative);
        versions.set(relative, `${stat.dev}:${stat.ino}:${stat.size}:${stat.mtimeMs}:${stat.ctimeMs}`);
        if (files.length > MAX_FILES || bytes > MAX_BYTES) throw new Error("Rust workspace exceeds the source limit");
      } else {
        exclude.push(absolute);
      }
    }
  }
  const roots = files.filter(file => /(?:^|\/)(?:lib|main)\.rs$/u.test(file) || /(?:^|\/)(?:bin|examples|tests)\/[^/]+\.rs$/u.test(file));
  if (!roots.length) roots.push(...files);
  if (!roots.length) throw new Error("No Rust sources in the workspace");
  if (roots.length > MAX_CRATES) throw new Error("Rust workspace exceeds the eight-crate limit");
  return { root, anchors: roots, exclude: [...new Set(exclude)], files, versions };
}

/**
 * Inline projects prevent Cargo metadata/build-script execution. An empty PATH and environment
 * also prevent rust-analyzer's toolchain probes from finding rustup, cargo, rustc or wrappers.
 * These settings require the outer offline MCP container with read-only tooling; they are not a sandbox.
 * @param {string} root @param {string[]} anchors @param {string[]} exclude @param {boolean} [reloadInlineProject]
 */
function rustInitializationOptions(root, anchors, exclude, reloadInlineProject = false) {
  return {
    linkedProjects: [
      {
        sysroot: null,
        sysroot_src: null,
        crates: anchors.map(relative => ({
          root_module: path.join(root, relative),
          edition: "2021",
          deps: [],
          cfg: [],
          env: {},
          is_workspace_member: true,
        })),
      },
    ],
    cargo: { autoreload: reloadInlineProject, buildScripts: { enable: false }, sysroot: null },
    procMacro: { enable: false },
    checkOnSave: false,
    workspace: { discoverConfig: null },
    files: { exclude, watcher: "client" },
    cachePriming: { enable: false },
    numThreads: 1,
  };
}

/** @param {string} scratch @returns {NodeJS.ProcessEnv} */
function rustEnvironment(scratch) {
  return { HOME: scratch, TMPDIR: scratch, XDG_CONFIG_HOME: scratch, CARGO_HOME: scratch, RUSTUP_HOME: scratch, PATH: "" };
}

/**
 * Client-side file watching keeps known modules live without letting server-side watchers
 * discover newly created repository configuration. Only metadata is retained, not source copies.
 * @param {string} root @param {string[]} files @param {Map<string, string>} versions
 * @param {Awaited<ReturnType<typeof openLspProject>>} project
 */
function liveRustProject(root, files, versions, project) {
  /** @param {string} relative */
  function metadata(relative) {
    const absolute = path.join(root, relative);
    if (fs.realpathSync(absolute) !== absolute) throw new Error("Rust source must not contain symlink components");
    const stat = fs.lstatSync(absolute);
    if (!stat.isFile() || stat.size > MAX_FILE_BYTES) throw new Error("Rust source is no longer available within the file-size limit");
    return { size: stat.size, signature: `${stat.dev}:${stat.ino}:${stat.size}:${stat.mtimeMs}:${stat.ctimeMs}` };
  }
  const opened = new Set();

  function refresh() {
    const current = files.map(relative => ({ relative, ...metadata(relative) }));
    if (current.reduce((total, file) => total + file.size, 0) > MAX_BYTES) throw new Error("Rust workspace exceeds the source limit");
    for (const { relative, signature } of current) {
      if (versions.get(relative) === signature) continue;
      const absolute = path.join(root, relative);
      const fd = fs.openSync(absolute, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
      let text;
      try {
        const stat = fs.fstatSync(fd);
        if (!stat.isFile() || stat.size > MAX_FILE_BYTES) throw new Error("Rust source exceeds the file-size limit");
        text = new TextDecoder("utf-8", { fatal: true }).decode(fs.readFileSync(fd));
        if (text.includes("\0") || metadata(relative).signature !== signature) throw new Error("Rust source changed while being read");
      } finally {
        fs.closeSync(fd);
      }
      const uri = pathToFileURL(absolute).href;
      if (opened.has(uri)) project.change({ uri, text });
      else project.open({ uri, text, languageId: "rust" });
      opened.add(uri);
      versions.set(relative, signature);
    }
  }

  return {
    ...project,
    /** @param {{uri: string, languageId: string, text: string}} document */
    open(document) {
      if (opened.has(document.uri)) project.change(document);
      else project.open(document);
      opened.add(document.uri);
    },
    /** @param {string} query */
    workspaceSymbols(query) {
      refresh();
      return project.workspaceSymbols(query);
    },
    /** @param {string} uri @param {import("./lsp_client.cjs").Position} position */
    references(uri, position) {
      refresh();
      return project.references(uri, position);
    },
  };
}

/**
 * @param {string} [workspace] @param {string} [toolRoot] @param {string} [scratch]
 */
async function openRustProject(workspace = "/workspace", toolRoot = "/rust", scratch = "/tmp") {
  const { root, anchors, exclude, files, versions } = rustProjectLayout(workspace);
  /** @type {(value: boolean) => void} */
  let indexed = () => {};
  /** @type {Promise<boolean>} */
  const indexing = new Promise(resolve => {
    indexed = resolve;
  });
  const project = await openLspProject({
    command: path.join(toolRoot, "rust-analyzer"),
    args: [],
    cwd: scratch,
    env: rustEnvironment(scratch),
    rootUri: pathToFileURL(root).href,
    // The first crate graph can precede VFS loading. Let rust-analyzer rebuild the
    // graph from the same inline project when its root modules arrive.
    initializationOptions: rustInitializationOptions(root, anchors, exclude, true),
    experimentalCapabilities: { serverStatusNotification: true },
    onNotification: (method, params) => {
      if (method === "experimental/serverStatus" && isRecord(params)) {
        if (params.health === "error") indexed(false);
        else if (params.quiescent === true) indexed(true);
      }
    },
  });
  let timer;
  try {
    const deadline = new Promise(resolve => {
      timer = setTimeout(resolve, INDEX_WAIT_MS, false);
    });
    if (!(await Promise.race([indexing, deadline]))) throw new LspMcpUnavailableError("Rust workspace indexing did not finish successfully");
  } catch (error) {
    await project.close();
    throw error;
  } finally {
    clearTimeout(timer);
  }
  return { project: liveRustProject(root, files, versions, project), anchors };
}

/**
 * @param {{path: string, languageId: string, text: string}} source
 * @param {string} [toolRoot] @param {string} [scratch]
 */
function rustDocumentSymbols(source, toolRoot = "/rust", scratch = "/tmp") {
  if (source.languageId !== "rust") throw new Error("Expected a Rust document");
  const virtual = path.join(scratch, "gh-aw-virtual-rust.rs");
  return collectLspDocumentSymbols({
    command: path.join(toolRoot, "rust-analyzer"),
    args: [],
    cwd: scratch,
    env: rustEnvironment(scratch),
    uri: pathToFileURL(virtual).href,
    languageId: "rust",
    text: source.text,
    initializationOptions: rustInitializationOptions(scratch, ["gh-aw-virtual-rust.rs"], []),
  });
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "rust",
  extensions: { ".rs": "rust" },
  ready: async project => project.alive(),
  documentSymbols: (source, scratch) => rustDocumentSymbols(source, "/rust", scratch),
  openProject: (workspace, scratch) => openRustProject(workspace, "/rust", scratch),
};

module.exports = { backend, openRustProject, rustDocumentSymbols, rustProjectLayout, rustInitializationOptions, rustEnvironment };
