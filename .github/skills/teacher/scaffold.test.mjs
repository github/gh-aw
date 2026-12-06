import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { ENGINE, ENGINE_DIR, LAYOUT, readLayout } from "./scaffold.mjs";
import { loadLayout } from "./build/layout.js";
import { checkApp } from "./check.mjs";

const ROOT = fileURLToPath(new URL("../../../", import.meta.url));
const SCAFFOLD = fileURLToPath(new URL("./scaffold.mjs", import.meta.url));

// The ceiling keeps `git rev-parse` from finding a checkout that holds $TMPDIR, so the script writes only into `tmp`.
const scaffold = (tmp, ...args) => execFileSync("node", [SCAFFOLD, ...args], { cwd: tmp, encoding: "utf8", stdio: "pipe", env: { ...process.env, GIT_CEILING_DIRECTORIES: dirname(tmp) } });
const temp = name => mkdtempSync(join(tmpdir(), `teacher-${name}-`));

test("scaffold writes the starter app, keeps existing files and adds deck stubs", () => {
  const tmp = temp("scaffold");
  const app = join(tmp, "app");
  assert.match(scaffold(tmp, "--dir", "app", "--title", "My <cards>"), /new: app\/decks\/teacher\.js, app\/index\.html/);
  for (const file of ENGINE) assert.ok(readFileSync(join(app, file)).equals(readFileSync(join(ENGINE_DIR, file))), file);
  const index = readFileSync(join(app, "index.html"), "utf8");
  assert.match(index, /<title>My &lt;cards&gt;<\/title>/);
  assert.match(index, /<script src="\.\/decks\/teacher\.js"><\/script>/);
  assert.deepEqual(checkApp(app, tmp).errors, []);

  writeFileSync(join(app, "decks/teacher.js"), "// my deck\n");
  assert.match(scaffold(tmp, "--dir", "app"), /new: none/);
  assert.equal(readFileSync(join(app, "decks/teacher.js"), "utf8"), "// my deck\n");

  scaffold(tmp, "--dir", "app", "--deck", "demo", "--deck-title", "Demo", "--subject", "src/demo");
  assert.match(readFileSync(join(app, "decks/demo.js"), "utf8"), /id: "demo"/);
  assert.match(readFileSync(join(app, "index.html"), "utf8"), /decks\/demo\.js"><\/script>\n\s*<script src="\.\/decks\/teacher\.js"/);
  assert.ok(checkApp(app, tmp, { ids: ["demo"] }).errors.some(e => e.includes("demo: summary must be a non-empty string")));
});

test("scaffold rejects a bad deck id and adds no starter next to a new deck", () => {
  const tmp = temp("deck");
  assert.throws(() => scaffold(tmp, "--dir", "app", "--deck", "Bad_ID"), /--deck must be lower-case kebab-case/);
  scaffold(tmp, "--deck", "demo", "--dir", "app");
  assert.deepEqual(readdirSync(join(tmp, "app/decks")), ["demo.js"]);
});

test("scaffold follows the layout file and refuses to guess without one", () => {
  const tmp = temp("layout");
  assert.throws(() => scaffold(tmp), /setup\.md/);
  mkdirSync(join(tmp, ".github"));
  writeFileSync(join(tmp, LAYOUT), "---\napp: site/static/cards\nserve: site/static\n---\n");
  assert.match(scaffold(tmp), /--directory site\/static .*\/cards\/$/m);
  assert.ok(existsSync(join(tmp, "site/static/cards/runtime.js")));
  assert.ok(existsSync(join(tmp, "site/static/cards/decks/teacher.js")));
});

test("readLayout parses front matter keys", () => {
  const md = "---\napp: site/static/cards  # app dir\nserve: 'site/static'\nurl:\n---\n# Layout\napp: ignored\n";
  assert.deepEqual(readLayout(md), { app: "site/static/cards", serve: "site/static" });
  assert.deepEqual(readLayout("# no front matter"), {});
  assert.equal(readLayout(readFileSync(join(ROOT, LAYOUT), "utf8")).app, "docs/public/teacher");
});

test("loadLayout resolves app, serve and page against the repository root", () => {
  const tmp = temp("load-layout");
  mkdirSync(join(tmp, ".github"));
  writeFileSync(join(tmp, LAYOUT), "---\napp: site/static/cards\nserve: site/static\nurl: https://example.com/cards/\n---\n");
  assert.deepEqual(loadLayout(tmp), { root: tmp, app: join(tmp, "site/static/cards"), serve: join(tmp, "site/static"), page: "cards/", url: "https://example.com/cards/" });
  writeFileSync(join(tmp, LAYOUT), "---\napp: cards\nserve: site\n---\n");
  assert.throws(() => loadLayout(tmp), /not inside serve/);
});

// This repository's app vendors the engine (scaffold.mjs); engine/ is what `gh skill install` ships, so the copies
// must stay identical.
test("engine/ matches the engine vendored in this repository's app", () => {
  const { app } = loadLayout(ROOT);
  for (const file of ENGINE) {
    assert.ok(readFileSync(join(app, file)).equals(readFileSync(join(ENGINE_DIR, file))), `${join(app, file)} differs from ${join(ENGINE_DIR, file)}; edit both (or rerun scaffold.mjs) so they match`);
  }
});

// Evidence is checked when a deck is written or refreshed (check.mjs), not here: an unrelated edit to a cited source
// file must not fail CI.
test("this repository's decks pass the schema and index checks", () => {
  assert.deepEqual(checkApp(loadLayout(ROOT).app, ROOT, { sources: false }).errors, []);
});
