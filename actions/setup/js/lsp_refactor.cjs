// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { fileURLToPath, pathToFileURL } = require("node:url");
const { isPosition, isRange } = require("./lsp_client.cjs");
const { isRecord, isSourcePath } = require("./lsp_mcp_common.cjs");
const { readGuardedFile, withGuardedDirectory, lstatGuard } = require("./symlink_guard.cjs");

const MAX_FILES = 2000;
const MAX_BYTES = 8 * 1024 * 1024;
const MAX_FILE_BYTES = 1024 * 1024;
const MAX_ENTRIES = 50000;
class RefactorError extends Error {}

const positionSchema = { type: "object", properties: { line: { type: "integer", minimum: 0 }, character: { type: "integer", minimum: 0 } }, required: ["line", "character"], additionalProperties: false };
const rangeSchema = { type: "object", properties: { start: positionSchema, end: positionSchema }, required: ["start", "end"], additionalProperties: false };
const sourceSchema = { type: "string", minLength: 1, maxLength: 512 };
const refactorActions = ["rename", "move", "extract"];
const extractKinds = ["function", "method", "variable", "constant"];
const refactorTool = {
  name: "refactor",
  description: "Apply native semantic rename, move, or extract to live workspace source. Returns not_supported when no safe native operation is available. Positions are zero-based UTF-16.",
  inputSchema: {
    type: "object",
    properties: {
      action: { type: "string", enum: refactorActions },
      path: { ...sourceSchema, description: "Source path relative to the primary checkout" },
      position: { ...positionSchema, description: "Symbol position, required for rename only" },
      new_name: { type: "string", minLength: 1, maxLength: 256, description: "New symbol name, required for rename only" },
      range: { ...rangeSchema, description: "Source selection, required for move and extract only" },
      destination: { ...sourceSchema, description: "Destination path relative to the primary checkout, required for move only" },
      kind: { type: "string", enum: extractKinds, description: "Kind of symbol to extract, required for extract only" },
    },
    required: ["action", "path"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: false },
};

/**
 * @typedef {{
 *   action: "rename",
 *   path: string,
 *   position: import("./lsp_client.cjs").Position,
 *   new_name: string,
 *   range?: never,
 *   destination?: never,
 *   kind?: never
 * } | {
 *   action: "move",
 *   path: string,
 *   range: import("./lsp_client.cjs").Range,
 *   destination: string,
 *   position?: never,
 *   new_name?: never,
 *   kind?: never
 * } | {
 *   action: "extract",
 *   path: string,
 *   range: import("./lsp_client.cjs").Range,
 *   kind: "function" | "method" | "variable" | "constant",
 *   position?: never,
 *   new_name?: never,
 *   destination?: never
 * }} RefactorArguments
 */

/** @param {Record<string, unknown>} args */
function validateArguments(args) {
  const keys = args.action === "rename" ? ["action", "path", "position", "new_name"] : args.action === "move" ? ["action", "path", "range", "destination"] : ["action", "path", "range", "kind"];
  if (
    typeof args.action !== "string" ||
    !refactorActions.includes(args.action) ||
    !isSourcePath(args.path) ||
    Object.keys(args).some(key => !keys.includes(key)) ||
    (args.action === "rename"
      ? !isPosition(args.position) || typeof args.new_name !== "string" || !args.new_name || args.new_name.length > 256 || /[\x00-\x1f\x7f]/u.test(args.new_name)
      : !isRange(args.range) || (args.action === "move" ? !isSourcePath(args.destination) || args.destination === args.path : typeof args.kind !== "string" || !extractKinds.includes(args.kind)))
  ) {
    throw new RefactorError("Invalid action-specific refactor arguments");
  }
}

/** @param {string} text */
function lineStarts(text) {
  const starts = [0];
  for (const match of text.matchAll(/\r\n|\r|\n/gu)) starts.push(match.index + match[0].length);
  return starts;
}

/** @param {string} text @param {import("./lsp_client.cjs").Position} point @param {number[]} [starts] */
function offsetOf(text, point, starts = lineStarts(text)) {
  const outside = "Refactor range is outside the document";
  if (!isPosition(point) || point.line >= starts.length) throw new RefactorError(outside);
  const offset = starts[point.line] + point.character;
  const next = starts[point.line + 1];
  const end = next === undefined ? text.length : next - (text[next - 1] === "\n" && text[next - 2] === "\r" ? 2 : 1);
  if (offset > end) throw new RefactorError(outside);
  if (offset > 0 && /[\uD800-\uDBFF]/u.test(text[offset - 1]) && /[\uDC00-\uDFFF]/u.test(text[offset] ?? "")) throw new RefactorError("Refactor range splits a UTF-16 character");
  return offset;
}

/** @typedef {{text: string, stat: import("node:fs").Stats}} FileState */
/** @param {string} workspace @param {(relative: string) => boolean} accepts */
function captureWorkspace(workspace, accepts) {
  /** @type {Map<string, FileState>} */
  const files = new Map();
  const queue = [""];
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
  let entries = 0,
    bytes = 0;
  while (queue.length) {
    const directory = queue.shift() ?? "";
    let children;
    try {
      children = withGuardedDirectory(path.join(workspace, directory), false, dir => fs.readdirSync(dir, { withFileTypes: true }));
    } catch (error) {
      throw new RefactorError(`Could not enumerate refactor workspace directory ${JSON.stringify(directory || ".")}`, { cause: error });
    }
    for (const child of children) {
      const relative = directory ? `${directory}/${child.name}` : child.name;
      if (++entries > MAX_ENTRIES) throw new RefactorError(`Refactor workspace exceeds its ${MAX_ENTRIES}-entry indexing limit in ${JSON.stringify(directory || ".")}`);
      if (!isSourcePath(relative)) continue;
      if (child.isDirectory()) queue.push(relative);
      else if (child.isFile() && accepts(relative)) {
        const filename = path.join(workspace, relative);
        const source = JSON.stringify(relative);
        let contents, stat;
        try {
          contents = readGuardedFile(filename, MAX_FILE_BYTES);
          stat = fs.lstatSync(filename);
        } catch (error) {
          throw new RefactorError(`Could not capture refactor source ${source}: expected a readable, isolated regular file of at most ${MAX_FILE_BYTES} bytes`, { cause: error });
        }
        let text;
        try {
          text = decoder.decode(contents);
        } catch (error) {
          throw new RefactorError(`Refactor source ${source} is not UTF-8 text`, { cause: error });
        }
        if (text.includes("\0")) throw new RefactorError(`Refactor source ${source} is not UTF-8 text`);
        bytes += Buffer.byteLength(text);
        if (files.size >= MAX_FILES || bytes > MAX_BYTES) throw new RefactorError(`Refactor workspace exceeds its ${MAX_FILES}-file or ${MAX_BYTES}-byte source limit at ${source}`);
        files.set(relative, { text, stat });
      }
    }
  }
  return files;
}

/** @param {string} relative @param {string[]} protectedFiles @param {string[]} protectedPathPrefixes */
function isProtectedRefactorPath(relative, protectedFiles, protectedPathPrefixes) {
  return protectedFiles.includes(path.basename(relative)) || protectedPathPrefixes.some(prefix => relative.startsWith(prefix));
}

/** @param {string} workspace @param {string} uri @param {(relative: string) => boolean} accepts @param {string[]} protectedFiles @param {string[]} protectedPathPrefixes */
function editPath(workspace, uri, accepts, protectedFiles, protectedPathPrefixes) {
  let absolute;
  try {
    absolute = fileURLToPath(uri);
  } catch {
    throw new RefactorError("Workspace edit requires a local file URI");
  }
  if (pathToFileURL(absolute).href !== uri) throw new RefactorError("Workspace edit requires a canonical file URI");
  const relative = path.relative(workspace, absolute);
  if (!isSourcePath(relative) || path.isAbsolute(relative) || !accepts(relative)) throw new RefactorError("Workspace edit is outside authorized source paths");
  if (isProtectedRefactorPath(relative, protectedFiles, protectedPathPrefixes)) throw new RefactorError("Workspace edit targets a protected file");
  return relative;
}

/** @param {import("./lsp_mcp_common.cjs").LspProject} project @param {string} backend @param {string} uri @param {RefactorArguments} args @param {string} [destination] @param {Map<string, string>} [texts] */
async function computeEdit(project, backend, uri, args, destination, texts) {
  if (args.action === "rename") return project.rename?.(uri, /** @type {import("./lsp_client.cjs").Position} */ args.position, /** @type {string} */ args.new_name) ?? null;
  const subtype = backend === "java" && args.kind === "method" ? "function" : args.kind;
  if (backend === "rust" && args.action === "extract" && args.kind === "method") return null;
  const kind = args.action === "move" ? "refactor.move" : backend === "rust" ? "refactor.extract" : `refactor.extract.${subtype}`;
  const actions = (await project.codeActions?.(uri, /** @type {import("./lsp_client.cjs").Range} */ args.range, kind)) ?? [];
  // Only TypeScript's interactive native move action accepts a caller-selected destination.
  if (args.action === "move" && backend !== "typescript") return null;
  const candidates = actions
    .filter(isRecord)
    .filter(
      action =>
        !action.disabled &&
        typeof action.kind === "string" &&
        (action.kind === kind || action.kind.startsWith(kind + ".")) &&
        (backend !== "rust" || args.action !== "extract" || (isRecord(action.data) && typeof action.data.id === "string" && action.data.id.split(":")[0] === `extract_${args.kind}`))
    );
  if (args.action === "extract") candidates.sort((a, b) => Number(b.isPreferred === true) - Number(a.isPreferred === true));
  for (const candidate of candidates) {
    if (backend === "typescript" && isRecord(candidate.command) && candidate.command.command === "_typescript.applyRefactoring") {
      const parameters = candidate.command.arguments;
      if (args.action === "move" && (!Array.isArray(parameters) || !isRecord(parameters[0]) || parameters[0].action !== "Move to file")) continue;
      if (!Array.isArray(parameters) || parameters.length !== 1 || !isRecord(parameters[0])) throw new RefactorError("Invalid native TypeScript refactor action");
      /** @type {Record<string, unknown>} */
      const native = { ...parameters[0], file: uri };
      if (args.action === "move") native.interactiveRefactorArguments = { targetFile: destination };
      const edit = await typeScriptEdit(project, native, args.action === "move" ? destination : undefined, texts);
      if (edit) return edit;
      continue;
    }
    if (args.action === "move" || candidate.command) continue;
    const resolved = candidate.edit ? candidate : await project.resolveCodeAction?.(candidate);
    // Commands (including commands accompanying an edit) are never executed.
    if (isRecord(resolved) && !resolved.disabled && !resolved.command && resolved.edit != null) return resolved.edit;
  }
  return null;
}

/** @param {import("./lsp_mcp_common.cjs").LspProject} project @param {Record<string, unknown>} native @param {string | undefined} destination @param {Map<string, string>} [texts] */
async function typeScriptEdit(project, native, destination, texts) {
  const response = await project.typeScriptRefactorEdits?.(native);
  if (!isRecord(response) || !isRecord(response.body) || !Array.isArray(response.body.edits)) return null;
  const documentChanges = [];
  const targetUri = destination === undefined ? undefined : pathToFileURL(destination).href;
  for (const file of response.body.edits) {
    if (!isRecord(file) || typeof file.fileName !== "string" || !Array.isArray(file.textChanges)) throw new RefactorError("Invalid native TypeScript edits");
    const fileUri = pathToFileURL(file.fileName).href;
    // getEditsForRefactor omits new-file markers for the requested move target.
    const create = file.isNewFile === true || (fileUri === targetUri && !texts?.has(fileUri));
    if (create) documentChanges.push({ kind: "create", uri: fileUri });
    const original = create ? "" : texts?.get(fileUri);
    if (original === undefined) throw new RefactorError("Native TypeScript edit targets an uncaptured file");
    const starts = lineStarts(original);
    const edits = file.textChanges.map(change => {
      if (!isRecord(change) || !isRecord(change.start) || !isRecord(change.end) || typeof change.newText !== "string") throw new RefactorError("Invalid native TypeScript text edit");
      const insertion = change.start.line === change.end.line && change.start.offset === change.end.offset;
      return { range: { start: typeScriptPosition(original, starts, change.start, insertion, create), end: typeScriptPosition(original, starts, change.end, insertion, create) }, newText: change.newText };
    });
    documentChanges.push({ textDocument: { uri: fileUri, version: null }, edits });
  }
  return { documentChanges };
}

/**
 * TypeScript edits can address a line's newline. Canonicalize those native
 * one-based offsets into LSP UTF-16 positions on the following line.
 * @param {string} text @param {number[]} starts @param {Record<string, unknown>} point @param {boolean} insertion @param {boolean} create
 */
function typeScriptPosition(text, starts, point, insertion, create) {
  if (create && insertion && text === "" && point.line === 0 && point.offset === 0) return { line: 0, character: 0 };
  if (typeof point.line !== "number" || typeof point.offset !== "number" || !Number.isSafeInteger(point.line) || !Number.isSafeInteger(point.offset) || point.line < 1 || point.offset < 1)
    throw new RefactorError("Invalid native TypeScript position");
  const line = point.line - 1;
  if (line >= starts.length) throw new RefactorError("Native TypeScript position is outside the document");
  let offset = starts[line] + point.offset - 1;
  // Native append actions use a one-past-EOF insertion position. LSP clients
  // clamp that character to the final line's length; accept only this sentinel.
  if (insertion && line === starts.length - 1 && offset === text.length + 1) offset = text.length;
  if (offset > (starts[line + 1] ?? text.length)) throw new RefactorError("Native TypeScript position is outside the document");
  let canonicalLine = line;
  while (canonicalLine + 1 < starts.length && starts[canonicalLine + 1] <= offset) canonicalLine++;
  return { line: canonicalLine, character: offset - starts[canonicalLine] };
}

/** @param {import("node:fs").Stats} a @param {import("node:fs").Stats} b */
const sameInode = (a, b) => a.dev === b.dev && a.ino === b.ino;

/** @param {import("node:fs").Stats} a @param {import("node:fs").Stats} b @param {number} links */
const sameFile = (a, b, links) => b.isFile() && sameInode(a, b) && b.nlink === links && a.mode === b.mode && a.size === b.size && a.mtimeMs === b.mtimeMs;

/** @param {unknown} error */
const isMissingPath = error => isRecord(error) && error.code === "ENOENT";

/**
 * Check bounded bytes via the pinned parent. Renaming to a backup or adding a
 * hard link can change ctime, so callers can opt out of comparing it to the
 * baseline while still requiring it to stay unchanged throughout the read.
 * @param {string} filename @param {FileState} expected @param {number} links @param {boolean} checkCtime @param {string} message
 */
function assertFileContents(filename, expected, links, checkCtime, message) {
  const before = lstatGuard(filename);
  if (!before || !sameFile(expected.stat, before, links) || (checkCtime && before.ctimeMs !== expected.stat.ctimeMs)) throw new RefactorError(message);
  const bytes = Buffer.from(expected.text);
  if (before.size !== bytes.length || bytes.length > MAX_FILE_BYTES) throw new RefactorError(message);
  const fd = fs.openSync(filename, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  try {
    const opened = fs.fstatSync(fd);
    if (!sameFile(before, opened, links) || before.ctimeMs !== opened.ctimeMs) throw new RefactorError(message);
    const content = Buffer.alloc(bytes.length);
    let offset = 0;
    while (offset < content.length) {
      const count = fs.readSync(fd, content, offset, content.length - offset, offset);
      if (!count) throw new RefactorError(message);
      offset += count;
    }
    const current = lstatGuard(filename);
    if (!content.equals(bytes) || !current || !sameFile(opened, current, links) || current.ctimeMs !== opened.ctimeMs) throw new RefactorError(message);
  } finally {
    fs.closeSync(fd);
  }
}

/** @param {Map<string, number>} parents */
function assertParentsUnchanged(parents) {
  for (const [parent, fd] of parents) {
    const current = withGuardedDirectory(parent, false, directory => {
      try {
        return fs.statSync(directory);
      } catch (error) {
        throw new RefactorError("Could not verify workspace edit parent directory", { cause: error });
      }
    });
    if (!sameInode(fs.fstatSync(fd), current)) throw new RefactorError("Workspace edit parent directory changed");
  }
}

/** @param {string} text @param {unknown[]} edits */
function applyTextEdits(text, edits) {
  const starts = lineStarts(text);
  const replacements = edits
    .map(item => {
      if (
        !isRecord(item) ||
        !isRange(item.range) ||
        typeof item.newText !== "string" ||
        item.newText.includes("\0") ||
        Buffer.from(item.newText, "utf8").toString("utf8") !== item.newText ||
        item.annotationId !== undefined ||
        (item.insertTextFormat !== undefined && item.insertTextFormat !== 1)
      )
        throw new RefactorError("Invalid workspace text edit");
      return { start: offsetOf(text, item.range.start, starts), end: offsetOf(text, item.range.end, starts), text: item.newText };
    })
    // At a shared start, retain the order of zero-length inserts before a replacement.
    .sort((a, b) => a.start - b.start || a.end - b.end);
  const parts = [];
  let end = 0;
  for (const item of replacements) {
    if (item.start < end) throw new RefactorError("Conflicting overlapping workspace edits");
    parts.push(text.slice(end, item.start), item.text);
    end = item.end;
  }
  parts.push(text.slice(end));
  return parts.join("");
}

/**
 * Validate the whole transformation before staging; hold all parent descriptors until commit
 * and rollback finish. Renames replace directory entries, never follow destination links.
 * @param {string} workspace @param {unknown} edit @param {Map<string, FileState>} baseline
 * @param {(relative: string) => boolean} accepts @param {string[]} protectedFiles
 * @param {(uri: string) => number | undefined} versionOf
 * @param {string[]} [protectedPathPrefixes]
 */
function applyWorkspaceEdit(workspace, edit, baseline, accepts, protectedFiles, versionOf, protectedPathPrefixes = []) {
  if (!isRecord(edit) || (edit.changes !== undefined && edit.documentChanges !== undefined)) throw new RefactorError("Invalid workspace edit");
  /** @type {Map<string, {text: string, original?: FileState, create: boolean}>} */
  const plan = new Map();
  const created = new Set();
  const changes = edit.documentChanges ?? (isRecord(edit.changes) ? Object.entries(edit.changes).map(([uri, edits]) => ({ textDocument: { uri, version: null }, edits })) : undefined);
  if (!Array.isArray(changes) || !changes.length || changes.length > MAX_FILES * 2) throw new RefactorError("Invalid or empty workspace edit");
  let total = 0;
  for (const change of changes) {
    if (!isRecord(change)) throw new RefactorError("Invalid workspace document change");
    if (change.kind !== undefined) {
      if (change.kind !== "create" || typeof change.uri !== "string" || change.options !== undefined || change.annotationId !== undefined) throw new RefactorError("Unsupported workspace resource operation");
      const relative = editPath(workspace, change.uri, accepts, protectedFiles, protectedPathPrefixes);
      if (baseline.has(relative) || created.has(relative)) throw new RefactorError("Conflicting workspace creation");
      created.add(relative);
      continue;
    }
    if (!isRecord(change.textDocument) || typeof change.textDocument.uri !== "string" || !Array.isArray(change.edits)) throw new RefactorError("Invalid workspace text document edit");
    const { uri, version } = change.textDocument;
    if (version !== null && (!Number.isSafeInteger(version) || versionOf(uri) !== version)) throw new RefactorError("Stale workspace document version");
    const relative = editPath(workspace, uri, accepts, protectedFiles, protectedPathPrefixes);
    if (plan.has(relative)) throw new RefactorError("Conflicting workspace document edits");
    const original = baseline.get(relative);
    if (!original && !created.has(relative)) throw new RefactorError("Workspace edit targets an uncaptured file");
    const result = applyTextEdits(original?.text ?? "", change.edits);
    const bytes = Buffer.byteLength(result);
    total += bytes;
    if (bytes > MAX_FILE_BYTES || total > MAX_BYTES) throw new RefactorError("Workspace edit exceeds its source limit");
    plan.set(relative, { text: result, original, create: created.has(relative) });
  }
  if ([...created].some(relative => !plan.has(relative))) throw new RefactorError("Workspace creation has no source edit");
  const files = [...plan];
  if (files.length > MAX_FILES) throw new RefactorError("Workspace edit exceeds its file limit");
  /** @type {Map<string, number>} */
  const parents = new Map();
  /** @type {{target: string, staged: string, backup: string, state: typeof files[number][1], owned: boolean, stagedStat?: import("node:fs").Stats, saved: boolean, installed: boolean}[]} */
  const staged = [];
  const transaction = randomUUID();
  let committed = false;
  try {
    for (const [index, [relative, state]] of files.entries()) {
      const parent = path.dirname(path.join(workspace, relative));
      if (!parents.has(parent)) {
        try {
          withGuardedDirectory(parent, false, directory => {
            // Duplicate the guard's final descriptor so it stays pinned through rollback.
            parents.set(parent, fs.openSync(`${directory}/.`, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_DIRECTORY));
          });
        } catch (error) {
          if (state.create && isMissingPath(error)) throw new RefactorError("Workspace edit destination parent directory must already exist", { cause: error });
          throw error;
        }
      }
      const directory = `/proc/self/fd/${parents.get(parent)}`;
      const target = path.join(directory, path.basename(relative));
      const temporary = path.join(directory, `.aw-refactor-${transaction}-${index}`);
      staged.push({ target, staged: temporary, backup: `${temporary}.bak`, state, owned: false, saved: false, installed: false });
    }
    for (const file of staged) {
      if (file.state.original) {
        assertFileContents(file.target, file.state.original, 1, true, "Stale workspace source; retry against current files");
      } else {
        try {
          fs.lstatSync(file.target);
          throw new RefactorError("Conflicting workspace destination");
        } catch (error) {
          if (!isMissingPath(error)) throw error;
        }
      }
      const fd = fs.openSync(file.staged, fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_EXCL | fs.constants.O_NOFOLLOW, file.state.original?.stat.mode ?? 0o644);
      file.owned = true;
      try {
        fs.writeFileSync(fd, file.state.text);
        if (file.state.original) fs.fchmodSync(fd, file.state.original.stat.mode & 0o777);
        fs.fsyncSync(fd);
        file.stagedStat = fs.fstatSync(fd);
      } finally {
        fs.closeSync(fd);
      }
    }
    assertParentsUnchanged(parents);
    for (const file of staged) {
      if (file.state.original) {
        const stat = lstatGuard(file.target);
        const stale = "Stale workspace source during commit";
        if (!stat || !sameFile(file.state.original.stat, stat, 1) || file.state.original.stat.ctimeMs !== stat.ctimeMs) throw new RefactorError(stale);
        fs.renameSync(file.target, file.backup);
        file.saved = true;
        // Validate the actual displaced inode before installing its replacement.
        assertFileContents(file.backup, file.state.original, 1, false, stale);
      }
      // Exclusive installation also detects a newly created destination after validation.
      fs.linkSync(file.staged, file.target);
      file.installed = true;
    }
    assertParentsUnchanged(parents);
    committed = true;
  } catch (error) {
    const failures = [];
    for (const file of [...staged].reverse()) {
      try {
        if (file.installed) {
          if (!file.stagedStat) throw new RefactorError("Missing staged file state during rollback");
          assertFileContents(file.target, { text: file.state.text, stat: file.stagedStat }, 2, false, "Workspace file changed during rollback");
          fs.unlinkSync(file.target);
        }
        if (file.saved) {
          // Do not overwrite a destination another writer created during installation.
          fs.linkSync(file.backup, file.target);
          fs.unlinkSync(file.backup);
        }
      } catch (rollbackError) {
        failures.push(rollbackError);
      }
    }
    if (failures.length) throw new RefactorError("Workspace edit rollback failed; stop editing and inspect transaction backups", { cause: new AggregateError([error, ...failures]) });
    throw error;
  } finally {
    const failures = [];
    for (const file of staged) {
      for (const temporary of [...(file.owned ? [file.staged] : []), ...(committed && file.saved ? [file.backup] : [])]) {
        try {
          fs.unlinkSync(temporary);
        } catch (error) {
          if (!isMissingPath(error)) failures.push(error);
        }
      }
    }
    for (const fd of parents.values()) {
      try {
        fs.closeSync(fd);
      } catch (error) {
        failures.push(error);
      }
    }
    if (failures.length)
      throw new RefactorError(committed ? "Workspace edit was applied, but transaction cleanup failed; stop and inspect transaction files" : "Workspace edit cleanup failed; stop and inspect transaction files", {
        cause: new AggregateError(failures),
      });
  }
  return { status: "applied", files: files.map(([relative]) => relative) };
}

module.exports = { RefactorError, refactorTool, validateArguments, captureWorkspace, computeEdit, applyWorkspaceEdit, applyTextEdits, isProtectedRefactorPath, offsetOf };
