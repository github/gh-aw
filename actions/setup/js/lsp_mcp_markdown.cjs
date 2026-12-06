// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");

// Pinned Marksman binary, provisioned on the runner and mounted read-only.
const TOOL_ROOT = "/lsp-mcp/markdown";
const EXTENSIONS = Object.freeze({ ".md": "markdown", ".markdown": "markdown" });
// Marksman indexes a folder only when it has one of these markers; otherwise it silently serves single files.
const ROOT_MARKERS = [".git", ".marksman.toml"];
const MAX_WALK_ENTRIES = 50000;
const HEADING_PREFIX = /^H[1-6]: /u;
const NO_ROOT_MARKER = "Markdown workspace queries require a .git or .marksman.toml marker at the checkout root";
const NO_SOURCES = "No Markdown sources in the workspace";

/** @param {string} scratch */
function spawnEnv(scratch) {
  // The slim image does not bundle ICU for Marksman's self-contained .NET runtime.
  return { HOME: scratch, TMPDIR: scratch, XDG_CONFIG_HOME: scratch, PATH: "/usr/bin:/bin", DOTNET_SYSTEM_GLOBALIZATION_INVARIANT: "1", DOTNET_CLI_TELEMETRY_OPTOUT: "1" };
}

/** @param {string} relative */
function isCandidate(relative) {
  return relative.length <= 512 && !/[\x00-\x1f\x7f\\:]/u.test(relative) && relative.split("/").every(part => part && !part.startsWith(".") && !["node_modules", "vendor"].includes(part.toLowerCase()));
}

/**
 * Find the first Markdown file in a bounded breadth-first walk that skips links,
 * hidden, vendored, and dependency trees. Marksman indexes the whole folder during
 * initialize, so one anchor is enough to issue each workspace query once.
 * @param {string} workspace @returns {string | undefined}
 */
function findMarkdownAnchor(workspace) {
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
      if (!isCandidate(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && Object.hasOwn(EXTENSIONS, path.posix.extname(relative).toLowerCase())) return relative;
    }
  }
  return undefined;
}

/** @param {string} workspace */
function hasRootMarker(workspace) {
  return ROOT_MARKERS.some(marker => {
    try {
      const stat = fs.lstatSync(path.join(workspace, marker));
      return stat.isDirectory() || stat.isFile();
    } catch {
      return false;
    }
  });
}

/** @param {{toolRoot?: string}} [options] */
function createMarkdownBackend({ toolRoot = TOOL_ROOT } = {}) {
  const command = `${toolRoot}/marksman`;
  return {
    name: "markdown",
    extensions: EXTENSIONS,
    capabilities: Object.freeze({ documentSymbols: true, workspaceSymbols: true, references: true }),
    /** @param {{path: string, languageId: string, text: string}} source @param {string} scratch */
    documentSymbols(source, scratch) {
      return collectLspDocumentSymbols({
        command,
        args: ["server"],
        cwd: scratch,
        env: spawnEnv(scratch),
        uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
        languageId: source.languageId,
        text: source.text,
      });
    },
    /** @param {string} workspace @param {string} scratch */
    async openProject(workspace, scratch) {
      if (!hasRootMarker(workspace)) throw new Error(NO_ROOT_MARKER);
      const anchor = findMarkdownAnchor(workspace);
      if (!anchor) throw new Error(NO_SOURCES);
      const project = await openLspProject({ command, args: ["server"], cwd: scratch, env: spawnEnv(scratch), rootUri: pathToFileURL(workspace).href });
      return {
        anchors: [anchor],
        project: {
          ...project,
          // Marksman finishes indexing before answering initialize and publishes no diagnostics for clean documents.
          analyzed: async () => project.alive(),
          /** @param {string} query */
          async workspaceSymbols(query) {
            // Workspace results carry an "H2: " level prefix that document symbols and heading text do not.
            return (await project.workspaceSymbols(query)).map(symbol => ({ ...symbol, name: symbol.name.replace(HEADING_PREFIX, "") }));
          },
        },
      };
    },
  };
}

const backend = createMarkdownBackend();

module.exports = { backend, createMarkdownBackend, findMarkdownAnchor, NO_ROOT_MARKER, NO_SOURCES };
