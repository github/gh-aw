#!/usr/bin/env node
// Checks the decks of a teacher flashcard app, wherever this skill is installed (`gh skill install`).
// Run from the root of your checkout:
//   node <skill-dir>/check.mjs [--dir DIR] [ID…]
// Each decks/<id>.js must register exactly one deck whose id matches the file name and passes the runtime's validate();
// every entity and relation must cite an existing path and, for a file, an anchor found in it; index.html must load
// every deck file (scaffold.mjs writes those tags). The app comes from LAYOUT (`app`), or --dir.
import { existsSync, readFileSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { runInNewContext } from "node:vm";
import { LAYOUT, readLayout, repoRoot } from "./build/layout.js";
import { deckIds, syncDeckScripts } from "./scaffold.mjs";

const HERE = dirname(fileURLToPath(import.meta.url));
const RUNTIME = join(HERE, "engine", "runtime.js");

const sandboxWithEngine = () => {
  const sandbox = {};
  sandbox.window = sandbox;
  runInNewContext(readFileSync(RUNTIME, "utf8"), sandbox, { filename: RUNTIME });
  return sandbox;
};

// The runtime's API (window.TeacherDeck), loaded without a DOM.
export const loadEngine = () => sandboxWithEngine().TeacherDeck;

// The deck definitions a deck file registers, in a fresh runtime.
export const loadDeckFile = file => {
  const sandbox = sandboxWithEngine();
  runInNewContext(readFileSync(file, "utf8"), sandbox, { filename: file });
  return [...sandbox.TeacherDeck.decks];
};

// Evidence of a valid deck against the repository at `root`: paths exist, files carry an anchor found in them.
export const checkSources = (def, root) => {
  const out = [];
  const texts = new Map();
  const check = (item, label) => {
    const file = join(root, item.path);
    const at = `${def.id}: ${label}: `;
    if (!existsSync(file)) return out.push(`${at}${item.path} does not exist`);
    const isDir = statSync(file).isDirectory();
    if (isDir) {
      if (item.anchor !== undefined) out.push(`${at}${item.path} is a directory, so it takes no anchor`);
      return;
    }
    if (item.anchor === undefined) return out.push(`${at}${item.path} is a file, so it needs an anchor`);
    if (!texts.has(file)) texts.set(file, readFileSync(file, "utf8"));
    if (!texts.get(file).includes(item.anchor)) out.push(`${at}anchor not found in ${item.path}: ${item.anchor}`);
  };
  def.entities.forEach((e, i) => check(e, `entities[${i}] (${e.id})`));
  def.relations.forEach((r, i) => check(r, `relations[${i}]`));
  return out;
};

// Every check of an app directory; `decks` summarizes the valid decks.
export const checkApp = (appDir, root, { ids = [], sources = true } = {}) => {
  const errors = [];
  const decks = [];
  const engine = loadEngine();
  const all = deckIds(appDir);
  for (const id of ids) if (!all.includes(id)) errors.push(`teacher: no deck file decks/${id}.js`);
  for (const id of ids.length ? all.filter(x => ids.includes(x)) : all) {
    const file = `decks/${id}.js`;
    let defs;
    try {
      defs = loadDeckFile(join(appDir, file));
    } catch (error) {
      errors.push(`${file}: ${error instanceof Error ? error.message : error}`);
      continue;
    }
    if (defs.length !== 1) {
      errors.push(`${file}: must register exactly one deck`);
      continue;
    }
    const [def] = defs;
    if (def?.id !== id) {
      errors.push(`${file}: registers deck "${def?.id}"; the file name must match the deck id`);
      continue;
    }
    const problems = engine.validate(def);
    errors.push(...problems);
    if (problems.length) continue;
    if (sources) errors.push(...checkSources(def, root));
    decks.push({ id, entities: def.entities.length, relations: def.relations.length, cards: engine.cards(def).length });
  }
  const index = join(appDir, "index.html");
  const html = existsSync(index) ? readFileSync(index, "utf8") : null;
  if (html === null || syncDeckScripts(html, all) !== html) errors.push("index.html: deck script tags are out of date; run scaffold.mjs");
  return { errors, decks };
};

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const { values: o, positionals } = parseArgs({ options: { dir: { type: "string" } }, allowPositionals: true });
  const root = repoRoot();
  const layoutFile = join(root, LAYOUT);
  const layout = existsSync(layoutFile) ? readLayout(readFileSync(layoutFile, "utf8")) : {};
  if (!o.dir && !layout.app) {
    console.error(`check: no app layout; follow ${join(HERE, "setup.md")} to discover this repository's docs and write ${LAYOUT}, or pass --dir DIR`);
    process.exit(1);
  }
  const appDir = join(root, o.dir || layout.app);
  const { errors, decks } = checkApp(appDir, root, { ids: positionals });
  for (const d of decks) console.log(`teacher: ${d.id}: ${d.entities} entities, ${d.relations} relations, ${d.cards} cards`);
  for (const e of errors) console.error(e);
  if (errors.length) {
    console.error(`teacher: ${errors.length} problem(s)`);
    process.exit(1);
  }
  console.log("teacher: ok");
}
