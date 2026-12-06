#!/usr/bin/env node
// Starts or extends a teacher flashcard app in the current repository, wherever this skill is installed (`gh skill install`).
// Run from the root of your checkout:
//   node <skill-dir>/scaffold.mjs [--dir DIR] [--title TEXT] [--deck ID] [--deck-title TEXT] [--subject TEXT]
// Engine files (engine/: runtime.js, runtime.d.ts) are copied from this skill's folder, so the installed skill version
// is the engine version; rerun after `gh skill update` to update them. index.html and deck files are written only when
// missing: --deck ID adds an empty decks/ID.js to fill in, and an app without decks starts with the starter deck in
// starter/ (a deck about the app itself). index.html's deck script tags, between its @decks-begin and @decks-end
// markers, are rewritten on every run to list decks/*.js.
// Paths come from the repository's app layout, LAYOUT front matter (`app`, `serve`, `url`), written on first run per
// setup.md; --dir overrides `app`. No layout and no --dir is an error: the layout differs per repository, so it is
// discovered, never assumed.
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { LAYOUT, readLayout, repoRoot } from "./build/layout.js";

export { LAYOUT, readLayout };

const HERE = dirname(fileURLToPath(import.meta.url));
export const ENGINE_DIR = join(HERE, "engine");

// Engine files, at the same path under engine/ and inside the app directory.
export const ENGINE = ["runtime.js", "runtime.d.ts"];

export const DECK_ID = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

export const starterIndex = (title, url = "") => `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
    <meta name="theme-color" content="#0d1117">
    <meta name="description" content="Flashcards that teach parts of this codebase: its entities and the relations between them.">
    <title>${esc(title)}</title>
${url ? `    <link rel="canonical" href="${esc(url)}">\n` : ""}  </head>
  <body>
    <noscript>These flashcards require JavaScript.</noscript>
    <script src="./runtime.js"></script>
    <!-- @decks-begin -->
    <!-- @decks-end -->
  </body>
</html>
`;

// Rewrites the block between the deck markers to load decks/<id>.js for each id; null when the markers are missing.
export const syncDeckScripts = (html, ids) => {
  const re = /(<!-- @decks-begin -->)[\s\S]*?(<!-- @decks-end -->)/;
  if (!re.test(html)) return null;
  return html.replace(re, (_, begin, end) => `${begin}\n${ids.map(id => `    <script src="./decks/${id}.js"></script>\n`).join("")}    ${end}`);
};

// An empty deck to fill in; invalid on purpose (no summary, no entities), so check.mjs reports it until it is written.
export const deckStub = (id, title, subject) => `// Flashcard deck for the teacher runtime (runtime.js). Format: the teacher skill's deck-format.md.
TeacherDeck.deck({
  id: ${JSON.stringify(String(id))},
  title: ${JSON.stringify(String(title))},
  subject: ${JSON.stringify(String(subject))},
  summary: "",
  entities: [],
  relations: [],
});
`;

// The starter deck (starter/deck.js): a deck about the app itself; its evidence paths point into the app folder.
export const starterDeck = appPath =>
  readFileSync(join(HERE, "starter", "deck.js"), "utf8")
    .split("%APP%")
    .join(appPath);

// Sorted ids of the deck files in an app directory.
export const deckIds = dir =>
  existsSync(join(dir, "decks"))
    ? readdirSync(join(dir, "decks"))
        .filter(f => f.endsWith(".js"))
        .map(f => f.slice(0, -3))
        .sort()
    : [];

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const { values: o } = parseArgs({
    options: { dir: { type: "string" }, title: { type: "string" }, deck: { type: "string" }, "deck-title": { type: "string" }, subject: { type: "string" } },
  });
  const root = repoRoot();
  const layoutFile = join(root, LAYOUT);
  const layout = existsSync(layoutFile) ? readLayout(readFileSync(layoutFile, "utf8")) : {};
  if (!o.dir && !layout.app) {
    console.error(`scaffold: no app layout; follow ${join(HERE, "setup.md")} to discover this repository's docs and write ${LAYOUT}, or pass --dir DIR`);
    process.exit(1);
  }
  if (o.deck !== undefined && (!DECK_ID.test(o.deck) || o.deck.length > 48)) {
    console.error("scaffold: --deck must be lower-case kebab-case, at most 48 characters");
    process.exit(1);
  }
  const dir = join(root, o.dir || layout.app);
  const serve = layout.serve && !o.dir ? join(root, layout.serve) : dirname(dir);
  const appPath = relative(root, dir).split(sep).join("/");

  mkdirSync(dir, { recursive: true });
  for (const file of ENGINE) copyFileSync(join(ENGINE_DIR, file), join(dir, file));
  const wrote = [];
  const create = (file, text) => {
    if (existsSync(file)) return;
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, text);
    wrote.push(relative(root, file).split(sep).join("/"));
  };
  if (o.deck) create(join(dir, "decks", `${o.deck}.js`), deckStub(o.deck, o["deck-title"] || o.deck, o.subject || o.deck));
  else if (!deckIds(dir).length) create(join(dir, "decks", "teacher.js"), starterDeck(appPath));
  const index = join(dir, "index.html");
  create(index, starterIndex(o.title || "Codebase flashcards", layout.url || ""));

  const ids = deckIds(dir);
  const html = readFileSync(index, "utf8");
  const synced = syncDeckScripts(html, ids);
  if (synced === null) {
    console.error(`scaffold: ${relative(root, index)} has no @decks-begin/@decks-end markers; restore them around the deck script tags`);
    process.exit(1);
  }
  if (synced !== html) writeFileSync(index, synced);
  console.log(`teacher: engine from ${relative(root, ENGINE_DIR) || ENGINE_DIR} in ${appPath}/; new: ${wrote.join(", ") || "none (kept existing files)"}; decks: ${ids.join(", ")}`);
  console.log(`preview: python3 -m http.server 4330 --bind 127.0.0.1 --directory ${relative(root, serve) || "."}  then open http://127.0.0.1:4330/${relative(serve, dir).split(sep).join("/")}/`);
}
