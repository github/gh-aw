import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { checkApp, checkSources, loadDeckFile } from "./check.mjs";
import { starterIndex, syncDeckScripts } from "./scaffold.mjs";

const CHECK = fileURLToPath(new URL("./check.mjs", import.meta.url));
const SCAFFOLD = fileURLToPath(new URL("./scaffold.mjs", import.meta.url));
const temp = name => mkdtempSync(join(tmpdir(), `teacher-${name}-`));
// The ceiling keeps `git rev-parse` from finding a checkout that holds $TMPDIR.
const run = (tmp, script, ...args) => execFileSync("node", [script, ...args], { cwd: tmp, encoding: "utf8", stdio: "pipe", env: { ...process.env, GIT_CEILING_DIRECTORIES: dirname(tmp) } });

const deckFile = defs => `${defs.map(d => `TeacherDeck.deck(${JSON.stringify(d)});`).join("\n")}\n`;
const minimal = id => ({
  id,
  title: "T",
  subject: "src",
  summary: "S.",
  entities: [
    { id: "a", kind: "module", name: "A", text: "A.", path: "src" },
    { id: "b", kind: "file", name: "B", text: "B.", path: "src/b.txt", anchor: "line two" },
  ],
  relations: [{ from: "a", verb: "has-a", to: "b", text: "A has B.", path: "src/b.txt", anchor: "line one" }],
});
// An app in `tmp/app` holding the given deck files and an index.html that loads them.
const app = (tmp, files) => {
  const dir = join(tmp, "app");
  mkdirSync(join(dir, "decks"), { recursive: true });
  for (const [name, text] of Object.entries(files)) writeFileSync(join(dir, "decks", name), text);
  writeFileSync(
    join(dir, "index.html"),
    syncDeckScripts(
      starterIndex("T"),
      Object.keys(files)
        .map(f => f.slice(0, -3))
        .sort()
    )
  );
  return dir;
};

test("checkSources reports missing paths, anchors that do not fit and anchors not found", () => {
  const tmp = temp("sources");
  mkdirSync(join(tmp, "src"));
  writeFileSync(join(tmp, "src/b.txt"), "line one\nline two\n");
  assert.deepEqual(checkSources(minimal("d"), tmp), []);
  const broken = minimal("d");
  broken.entities[0].path = "missing";
  broken.entities[1].anchor = undefined;
  broken.relations[0].path = "src";
  const absent = minimal("d");
  absent.relations[0].anchor = "line three";
  assert.deepEqual(checkSources(broken, tmp), ["d: entities[0] (a): missing does not exist", "d: entities[1] (b): src/b.txt is a file, so it needs an anchor", "d: relations[0]: src is a directory, so it takes no anchor"]);
  assert.deepEqual(checkSources(absent, tmp), ["d: relations[0]: anchor not found in src/b.txt: line three"]);
});

test("a deck file must register exactly one deck", () => {
  const tmp = temp("two");
  const dir = app(tmp, { "a.js": deckFile([minimal("a"), minimal("a")]) });
  assert.equal(loadDeckFile(join(dir, "decks/a.js")).length, 2);
  assert.ok(checkApp(dir, tmp).errors.includes("decks/a.js: must register exactly one deck"));
});

test("a deck file's name must match its deck id", () => {
  const tmp = temp("name");
  const dir = app(tmp, { "a.js": deckFile([minimal("b")]) });
  assert.ok(checkApp(dir, tmp).errors.some(e => e.includes("the file name must match the deck id")));
});

test("index.html must load every deck file", () => {
  const tmp = temp("index");
  const dir = app(tmp, { "a.js": deckFile([minimal("a")]) });
  writeFileSync(join(dir, "decks/c.js"), deckFile([minimal("c")]));
  assert.ok(checkApp(dir, tmp, { sources: false }).errors.includes("index.html: deck script tags are out of date; run scaffold.mjs"));
});

test("check.mjs passes the starter app and fails a deck with an unknown kind", () => {
  const tmp = temp("cli");
  run(tmp, SCAFFOLD, "--dir", "app");
  const out = run(tmp, CHECK, "--dir", "app");
  assert.match(out, /^teacher: teacher: 10 entities, 12 relations, 20 cards$/m);
  assert.match(out, /^teacher: ok$/m);
  const file = join(tmp, "app/decks/teacher.js");
  const text = readFileSync(file, "utf8").replace("  entities: [\n", '  entities: [\n    { id: "extra", kind: "thing", name: "Extra", text: "Extra.", path: "app" },\n');
  writeFileSync(file, text);
  assert.throws(
    () => run(tmp, CHECK, "--dir", "app"),
    error => error.status === 1 && /unknown kind "thing"/.test(error.stderr)
  );
});
