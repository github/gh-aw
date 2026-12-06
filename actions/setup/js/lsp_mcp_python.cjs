// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { isSourcePath, LspMcpUnavailableError } = require("./lsp_mcp_common.cjs");

const PYRIGHT_SERVER = "/pyright/lib/node_modules/pyright/langserver.index.js";
const PYRIGHT_GUARD = path.join(__dirname, "lsp_mcp_python_guard.cjs");
const MAX_WALK_ENTRIES = 50000;
const MAX_WORKSPACE_FILE_BYTES = 1024 * 1024;
const MAX_ANCHOR_READ_BYTES = 8 * 1024 * 1024;
const MAX_CHANGED_FILES = 2000;
const MAX_CHANGED_BYTES = 8 * 1024 * 1024;
const extensions = { ".py": "python", ".pyi": "python" };

/** @param {string} root @param {string} relative @param {{bytes: number, exceeded: boolean}} budget */
function isReadableSource(root, relative, budget) {
  let fd;
  try {
    const real = fs.realpathSync(path.join(root, relative));
    if (!real.startsWith(root + path.sep)) return false;
    fd = fs.openSync(real, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || stat.size > MAX_WORKSPACE_FILE_BYTES) return false;
    if (stat.size > budget.bytes) {
      budget.exceeded = true;
      return false;
    }
    budget.bytes -= stat.size;
    const bytes = Buffer.alloc(stat.size + 1);
    let size = 0;
    while (size < bytes.length) {
      const count = fs.readSync(fd, bytes, size, bytes.length - size, null);
      if (!count) break;
      size += count;
    }
    return size === stat.size && !new TextDecoder("utf-8", { fatal: true }).decode(bytes.subarray(0, size)).includes("\0");
  } catch {
    return false;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

/** Find one bounded, readable Python source to start analysis of the live workspace. @param {string} workspace */
function findPythonAnchor(workspace) {
  let root;
  try {
    root = fs.realpathSync(workspace);
  } catch {
    return undefined;
  }
  const budget = { bytes: MAX_ANCHOR_READ_BYTES, exceeded: false };
  const queue = [""];
  let seen = 0;
  for (let index = 0; index < queue.length; index++) {
    const dir = queue[index];
    let entries;
    try {
      entries = fs.readdirSync(path.join(workspace, dir), { withFileTypes: true });
    } catch {
      continue;
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES) throw new LspMcpUnavailableError("Python workspace source search exceeded its entry limit");
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && Object.hasOwn(extensions, path.posix.extname(relative).toLowerCase()) && isReadableSource(root, relative, budget)) return relative;
    }
  }
  if (budget.exceeded) throw new LspMcpUnavailableError("Python workspace source search exceeded its read budget");
  return undefined;
}

/** @param {import("node:fs").Stats} stat */
function fileVersion(stat) {
  return `${stat.dev}:${stat.ino}:${stat.size}:${stat.mtimeMs}:${stat.ctimeMs}`;
}

/** @param {string} root */
function pythonFileVersions(root) {
  /** @type {Map<string, {version: string, size: number}>} */
  const files = new Map();
  const queue = [""];
  let seen = 0;
  for (let index = 0; index < queue.length; index++) {
    const dir = queue[index];
    let entries;
    try {
      const absolute = path.join(root, dir);
      if (fs.realpathSync(absolute) !== absolute) {
        if (!dir) throw new LspMcpUnavailableError("Python workspace is unavailable");
        continue;
      }
      entries = fs.readdirSync(absolute, { withFileTypes: true });
    } catch (error) {
      if (!dir) throw new LspMcpUnavailableError("Python workspace is unavailable", { cause: error });
      continue;
    }
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES) throw new LspMcpUnavailableError("Python workspace source search exceeded its entry limit");
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && Object.hasOwn(extensions, path.posix.extname(relative).toLowerCase())) {
        const absolute = path.join(root, relative);
        try {
          if (fs.realpathSync(absolute) !== absolute) continue;
          const stat = fs.lstatSync(absolute);
          if (stat.isFile() && stat.size <= MAX_WORKSPACE_FILE_BYTES) files.set(relative, { version: fileVersion(stat), size: stat.size });
        } catch {
          continue;
        }
      }
    }
  }
  return files;
}

/**
 * Keep only file metadata between queries; changed source is read from the live checkout.
 * @param {string} workspace @param {string} root
 * @param {ReturnType<typeof pythonFileVersions>} versions
 * @param {Awaited<ReturnType<typeof openLspProject>>} project
 */
function livePythonProject(workspace, root, versions, project) {
  const opened = new Set();
  /** @param {string} relative */
  const uriOf = relative => pathToFileURL(path.join(workspace, relative)).href;

  /** @param {{uri: string, languageId: string, text: string}} document */
  function open(document) {
    if (opened.has(document.uri)) project.change(document);
    else project.open(document);
    opened.add(document.uri);
  }

  /** @param {string} uri */
  function closeDocument(uri) {
    if (opened.delete(uri)) project.closeDocument(uri);
  }

  function refresh() {
    const current = pythonFileVersions(root);
    const changed = [...current].filter(([relative, file]) => versions.get(relative)?.version !== file.version);
    if (changed.length > MAX_CHANGED_FILES || changed.reduce((total, [, file]) => total + file.size, 0) > MAX_CHANGED_BYTES) {
      throw new LspMcpUnavailableError("Python workspace changes exceed the source synchronization limit");
    }
    for (const [relative, expected] of changed) {
      const absolute = path.join(root, relative);
      const fd = fs.openSync(absolute, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
      let text;
      try {
        const stat = fs.fstatSync(fd);
        if (!stat.isFile() || fileVersion(stat) !== expected.version) throw new LspMcpUnavailableError("Python source changed while being read; retry");
        const bytes = Buffer.alloc(stat.size + 1);
        let size = 0;
        while (size < bytes.length) {
          const count = fs.readSync(fd, bytes, size, bytes.length - size, null);
          if (!count) break;
          size += count;
        }
        let resolved;
        try {
          resolved = fs.realpathSync(absolute);
        } catch (error) {
          throw new LspMcpUnavailableError("Python source changed while being read; retry", { cause: error });
        }
        if (size !== stat.size || fileVersion(fs.lstatSync(absolute)) !== expected.version || resolved !== absolute) {
          throw new LspMcpUnavailableError("Python source changed while being read; retry");
        }
        try {
          text = new TextDecoder("utf-8", { fatal: true }).decode(bytes.subarray(0, size));
        } catch {
          text = undefined;
        }
      } finally {
        fs.closeSync(fd);
      }
      const uri = uriOf(relative);
      if (text === undefined || text.includes("\0")) closeDocument(uri);
      else open({ uri, languageId: "python", text });
    }
    for (const relative of versions.keys()) {
      if (!current.has(relative)) closeDocument(uriOf(relative));
    }
    versions.clear();
    for (const [relative, file] of current) versions.set(relative, file);
  }

  return {
    ...project,
    open,
    /** @param {{uri: string, text: string}} document */
    change(document) {
      if (opened.has(document.uri)) project.change(document);
      else open({ ...document, languageId: "python" });
    },
    closeDocument,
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

/** @param {string} scratch @param {string} server */
function launchOptions(scratch, server) {
  return {
    command: process.execPath,
    args: [server, "--stdio"],
    cwd: scratch,
    env: { HOME: scratch, TMPDIR: scratch, PATH: "/nonexistent", NODE_OPTIONS: `--require=${JSON.stringify(PYRIGHT_GUARD)}` },
  };
}

/** @param {import("./lsp_mcp_common.cjs").Source} source @param {string} [scratch] @param {string} [server] */
function documentSymbols(source, scratch = "/tmp", server = PYRIGHT_SERVER) {
  return collectLspDocumentSymbols({
    ...launchOptions(scratch, server),
    uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
    languageId: source.languageId,
    text: source.text,
  });
}

/** @param {string} workspace @param {string} [scratch] @param {string} [server] */
async function openProject(workspace, scratch = "/tmp", server = PYRIGHT_SERVER) {
  const anchor = findPythonAnchor(workspace);
  if (!anchor) throw new LspMcpUnavailableError("No readable Python sources in the workspace");
  let root;
  try {
    root = fs.realpathSync(workspace);
  } catch (error) {
    throw new LspMcpUnavailableError("Python workspace is unavailable", { cause: error });
  }
  const versions = pythonFileVersions(root);
  const project = await openLspProject({
    ...launchOptions(scratch, server),
    rootUri: pathToFileURL(workspace).href,
  });
  return { project: livePythonProject(workspace, root, versions, project), anchors: [anchor] };
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "python",
  extensions,
  documentSymbols(source, scratch) {
    return documentSymbols(source, scratch);
  },
  openProject(workspace, scratch) {
    return openProject(workspace, scratch);
  },
};

module.exports = { backend, documentSymbols, findPythonAnchor, openProject };
