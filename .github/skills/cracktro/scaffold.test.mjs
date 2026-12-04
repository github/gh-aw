import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { checkSource, installSource, LAYOUT, rawUrl, readLayout, starterSlides } from "./scaffold.mjs";
import { parseSlides } from "../../../docs/src/lib/cracktro/slides.js";

const ROOT = fileURLToPath(new URL("../../../", import.meta.url));
const SCAFFOLD = fileURLToPath(new URL("./scaffold.mjs", import.meta.url));

test("installSource reads gh skill install metadata, else github/gh-aw main", () => {
  const md = "---\nmetadata:\n    github-ref: refs/tags/v2.0.0\n    github-repo: https://github.com/octo/fork\nname: cracktro\n---\n";
  assert.deepEqual(installSource(md), { repo: "octo/fork", ref: "refs/tags/v2.0.0" });
  assert.deepEqual(installSource("---\nname: cracktro\n---\n"), { repo: "github/gh-aw", ref: "main" });
  assert.equal(rawUrl("octo/fork", "refs/heads/a b", "x/y.js"), "https://raw.githubusercontent.com/octo/fork/refs/heads/a%20b/x/y.js");
});

test("checkSource requires --trust-source to leave the installed source", () => {
  const installed = { repo: "github/gh-aw", ref: "main" };
  assert.equal(checkSource({ installed, requested: installed }), "");
  assert.match(checkSource({ installed, requested: { repo: "evil/fork", ref: "main" } }), /evil\/fork@main.*--trust-source/);
  assert.match(checkSource({ installed, requested: { repo: "github/gh-aw", ref: "refs/pull/1/head" } }), /--trust-source/);
  assert.equal(checkSource({ installed, requested: { repo: "evil/fork", ref: "x" }, trusted: true }), "");
});

test("scaffold refuses an overridden source without --trust-source before fetching", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-trust-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--dir", "deck", "--source", "evil/fork"], { cwd: dir, encoding: "utf8", stdio: "pipe" });
  assert.throws(run, /evil\/fork@.*--trust-source/);
  assert.ok(!existsSync(join(dir, "deck")));
});

test("scaffold writes a valid starter deck and keeps existing talk files", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-scaffold-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--from", ROOT, "--dir", "deck", "--title", "My <talk>"], { cwd: dir, encoding: "utf8" });
  assert.match(run(), /new: deck\/index\.html, deck\/deck\.js, deck\/slides\.md/);
  const slides = parseSlides(readFileSync(join(dir, "deck/slides.md"), "utf8"));
  assert.equal(slides[0].heading, "My <talk>");
  assert.deepEqual(
    slides.slice(1, 6).map(slide => slide.id),
    ["features", "feature-stage", "feature-sound-and-skins", "feature-interaction", "feature-data-story"]
  );
  const deck = readFileSync(join(dir, "deck/deck.js"), "utf8");
  assert.match(deck, /const TITLE = "My <talk>";/);
  assert.ok(deck.indexOf('group: "features"') < deck.indexOf('group: "build"'));
  // Every slide list section matches a slide object id, or a band header's pinned id in BANDS.
  for (const s of slides) assert.match(deck, new RegExp(`id: "${s.id}"|\\[[^\\]]*"${s.id}"\\],`), s.id);
  for (const id of [
    "navigate",
    "kiosk-captions-and-voice",
    "features",
    "feature-stage",
    "feature-sound-and-skins",
    "feature-interaction",
    "feature-data-story",
    "prompt-the-skill",
    "data-driven-augmentation",
    "show-evidence",
    "slide-map-and-timer",
    "how-the-voice-works",
    "design-a-theme",
    "sound-is-data",
    "make-it-yours",
  ])
    assert.ok(
      slides.some(s => s.id === id),
      id
    );
  assert.match(deck, /CracktroDeck\.synth\(\{\s*muted: true/);
  execFileSync("node", ["--check", join(dir, "deck/deck.js")]);
  assert.match(readFileSync(join(dir, "deck/index.html"), "utf8"), /<title>My &lt;talk&gt;<\/title>/);
  assert.deepEqual(readFileSync(join(dir, "deck/runtime.js")), readFileSync(join(ROOT, "docs/public/cracktro/runtime.js")));
  writeFileSync(join(dir, "deck/deck.js"), "// my talk\n");
  assert.match(run(), /new: none/);
  assert.equal(readFileSync(join(dir, "deck/deck.js"), "utf8"), "// my talk\n");
  assert.equal(parseSlides(starterSlides("Talk"))[0].heading, "Talk");
});

test("scaffold defaults the starter title to Cracktro", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-default-title-"));
  execFileSync("node", [SCAFFOLD, "--from", ROOT, "--dir", "deck"], { cwd: dir, encoding: "utf8" });
  assert.match(readFileSync(join(dir, "deck/index.html"), "utf8"), /<title>Cracktro<\/title>/);
  assert.match(readFileSync(join(dir, "deck/deck.js"), "utf8"), /const TITLE = "Cracktro";/);
  assert.equal(parseSlides(readFileSync(join(dir, "deck/slides.md"), "utf8"))[0].heading, "Cracktro");
});

test("readLayout parses front matter keys", () => {
  const md = "---\ndeck: site/static/talk  # deck dir\nslides: '.github/talk/slides.md'\nurl:\n---\n# Layout\ndeck: ignored\n";
  assert.deepEqual(readLayout(md), { deck: "site/static/talk", slides: ".github/talk/slides.md" });
  assert.deepEqual(readLayout("# no front matter"), {});
  assert.equal(readLayout(readFileSync(join(ROOT, LAYOUT), "utf8")).deck, "docs/public/cracktro");
});

test("scaffold follows the layout file and refuses to guess without one", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-layout-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--from", ROOT, "--title", "T"], { cwd: dir, encoding: "utf8", stdio: "pipe" });
  assert.throws(run, /setup\.md/);
  mkdirSync(join(dir, ".github"));
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nslides: .github/talk/slides.md\nserve: site/static\n---\n");
  const out = run();
  assert.match(out, /--directory site\/static .*\/talk\/$/m);
  assert.ok(existsSync(join(dir, "site/static/talk/runtime.js")));
  assert.ok(existsSync(join(dir, ".github/talk/slides.md")));
  assert.ok(!existsSync(join(dir, "site/static/talk/slides.md")));
});
