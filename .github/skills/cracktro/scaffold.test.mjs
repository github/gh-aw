import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { installSource, rawUrl, starterSlides } from "./scaffold.mjs";
import { parseSlides } from "../../../docs/src/lib/cracktro/slides.js";

const ROOT = fileURLToPath(new URL("../../../", import.meta.url));
const SCAFFOLD = fileURLToPath(new URL("./scaffold.mjs", import.meta.url));

test("installSource reads gh skill install metadata, else github/gh-aw main", () => {
  const md = "---\nmetadata:\n    github-ref: refs/tags/v2.0.0\n    github-repo: https://github.com/octo/fork\nname: cracktro\n---\n";
  assert.deepEqual(installSource(md), { repo: "octo/fork", ref: "refs/tags/v2.0.0" });
  assert.deepEqual(installSource("---\nname: cracktro\n---\n"), { repo: "github/gh-aw", ref: "main" });
  assert.equal(rawUrl("octo/fork", "refs/heads/a b", "x/y.js"), "https://raw.githubusercontent.com/octo/fork/refs/heads/a%20b/x/y.js");
});

test("scaffold writes a valid starter deck and keeps existing talk files", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-scaffold-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--from", ROOT, "--dir", "deck", "--title", "My <talk>"], { cwd: dir, encoding: "utf8" });
  assert.match(run(), /new: index\.html, deck\.js, slides\.md/);
  const slides = parseSlides(readFileSync(join(dir, "deck/slides.md"), "utf8"));
  assert.deepEqual(slides.map(s => s.id), ["title", "getting-started"]);
  const deck = readFileSync(join(dir, "deck/deck.js"), "utf8");
  for (const s of slides) assert.match(deck, new RegExp(`id: "${s.id}"`));
  execFileSync("node", ["--check", join(dir, "deck/deck.js")]);
  assert.match(readFileSync(join(dir, "deck/index.html"), "utf8"), /<title>My &lt;talk&gt;<\/title>/);
  assert.deepEqual(readFileSync(join(dir, "deck/runtime.js")), readFileSync(join(ROOT, "docs/public/cracktro/runtime.js")));
  assert.match(run(), /new: none/);
  assert.equal(parseSlides(starterSlides("Talk"))[0].heading, "Talk");
});
