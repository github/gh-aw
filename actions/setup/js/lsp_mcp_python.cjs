// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");

const PYRIGHT_SERVER = "/pyright/lib/node_modules/pyright/langserver.index.js";
const PYRIGHT_GUARD = path.join(__dirname, "lsp_mcp_python_guard.cjs");
const MAX_PATH_LENGTH = 512;
const MAX_WALK_ENTRIES = 50000;
const MAX_WORKSPACE_FILE_BYTES = 1024 * 1024;
const MAX_ANCHOR_READ_BYTES = 8 * 1024 * 1024;
const extensions = { ".py": "python", ".pyi": "python" };

/** @param {string} relative */
function isSourcePath(relative) {
  return relative.length > 0 && relative.length <= MAX_PATH_LENGTH && !/[\x00-\x1f\x7f\\:]/u.test(relative) && relative.split("/").every(part => part && !part.startsWith(".") && !["node_modules", "vendor"].includes(part.toLowerCase()));
}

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
      if (++seen > MAX_WALK_ENTRIES) throw new Error("Python workspace source search exceeded its entry limit");
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && Object.hasOwn(extensions, path.posix.extname(relative).toLowerCase()) && isReadableSource(root, relative, budget)) return relative;
    }
  }
  if (budget.exceeded) throw new Error("Python workspace source search exceeded its read budget");
  return undefined;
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

/** @param {{path: string, languageId: string, text: string}} source @param {string} scratch @param {string} [server] */
function documentSymbols(source, scratch, server = PYRIGHT_SERVER) {
  return collectLspDocumentSymbols({
    ...launchOptions(scratch, server),
    uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
    languageId: source.languageId,
    text: source.text,
  });
}

/** @param {string} workspace @param {string} scratch @param {string} [server] */
async function openProject(workspace, scratch, server = PYRIGHT_SERVER) {
  const anchor = findPythonAnchor(workspace);
  if (!anchor) throw new Error("No readable Python sources in the workspace");
  const project = await openLspProject({
    ...launchOptions(scratch, server),
    rootUri: pathToFileURL(workspace).href,
  });
  return { project, anchors: [anchor] };
}

const backend = {
  name: "python",
  extensions,
  /** @param {{path: string, languageId: string, text: string}} source @param {string} scratch */
  documentSymbols(source, scratch) {
    return documentSymbols(source, scratch);
  },
  /** @param {string} workspace @param {string} scratch */
  openProject(workspace, scratch) {
    return openProject(workspace, scratch);
  },
};

module.exports = { backend, documentSymbols, findPythonAnchor, openProject };
