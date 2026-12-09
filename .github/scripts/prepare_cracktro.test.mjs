import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";
import { promisify } from "node:util";
import { runInNewContext } from "node:vm";
import { ensureCracktro, prepareCracktro, stageRelease } from "./prepare_cracktro.mjs";

function temporaryDirectory(t) {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-test-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
}

test("concurrent builds publish exactly one complete release", async t => {
  const cache = temporaryDirectory(t);
  const script = `
    import { writeFileSync } from "node:fs";
    import { join } from "node:path";
    import { stageRelease } from ${JSON.stringify(new URL("./prepare_cracktro.mjs", import.meta.url).href)};
    process.stdout.write(stageRelease(process.argv[1], "a", dir => {
      writeFileSync(join(dir, "runtime.js"), "runtime");
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 50);
      writeFileSync(join(dir, "integration.js"), "build");
    }, ["runtime.js", "integration.js"]));
  `;
  const run = () => promisify(execFile)(process.execPath, ["--input-type=module", "-e", script, cache]);
  const results = await Promise.all(Array.from({ length: 4 }, run));
  assert.deepEqual(readdirSync(cache), ["a"]);
  for (const { stdout } of results) assert.equal(stdout, join(cache, "a"));
  assert.equal(readFileSync(join(cache, "a", "integration.js"), "utf8"), "build");
});

test("a failed upgrade preserves the old release and a retry publishes the new one", t => {
  const cache = temporaryDirectory(t);
  const stage = (revision, fill) => stageRelease(cache, revision, fill, ["runtime.js"]);
  const write = value => dir => writeFileSync(join(dir, "runtime.js"), value);
  const a = stage("a", write("first"));
  assert.throws(() => stage("b", () => {}), /did not stage all required files/);
  assert.deepEqual(readdirSync(cache), ["a"]);
  const b = stage("b", write("second"));
  assert.equal(
    stage("a", () => assert.fail("cached release fetched again")),
    a
  );
  assert.equal(readFileSync(join(a, "runtime.js"), "utf8"), "first");
  assert.equal(readFileSync(join(b, "runtime.js"), "utf8"), "second");
});

test("the deck gets same-origin release assets without copying skill files or replacing site fonts", async t => {
  const deck = temporaryDirectory(t);
  const skill = ensureCracktro();
  prepareCracktro(skill, deck);
  const { runtimeRelease } = await import(pathToFileURL(join(skill, "release.mjs")).href);
  const layout = readFileSync(new URL("../cracktro.md", import.meta.url), "utf8");
  assert.deepEqual(runtimeRelease(readFileSync(join(deck, "runtime.js"), "utf8")), { repo: "githubnext/cracktro", tag: /^release: (.+)$/m.exec(layout)[1] });
  for (const file of ["runtime.d.ts", "pdf.js", "debug.js", "diagnose.js", "fonts/MonaspaceNeonVF.woff", "assets/avatars/mona.jpg", "assets/avatars/ducky.jpg"]) {
    assert.deepEqual(readFileSync(join(deck, file)), readFileSync(join(skill, "engine", file)), file);
  }
  assert.deepEqual(readFileSync(join(deck, "cracktro-LICENSE.txt")), readFileSync(join(skill, "LICENSE")));
  assert.ok(!existsSync(join(deck, "fonts/MonaSansVF.woff2")));
  assert.ok(existsSync(new URL("../../docs/public/fonts/MonaSansVF.woff2", import.meta.url)));
  assert.ok(!existsSync(join(deck, "SKILL.md")));
});

test("the upstream metadata integration builds the host's reading view, captions and slide index", async t => {
  const build = pathToFileURL(join(ensureCracktro(), "build/"));
  const { default: integration } = await import(new URL("integration.js", build).href);
  const { loadSlides } = await import(new URL("slides.js", build).href);
  const out = temporaryDirectory(t);
  const deck = join(out, "cracktro");
  const html = readFileSync(new URL("../../docs/public/cracktro/index.html", import.meta.url), "utf8");
  mkdirSync(deck);
  writeFileSync(join(deck, "index.html"), html);
  const publicDir = new URL("../../docs/public/", import.meta.url);
  const { hooks } = integration();
  hooks["astro:config:setup"]({
    config: { site: "https://github.github.com", base: "/gh-aw/", publicDir },
    updateConfig() {},
  });
  await hooks["astro:build:done"]({ dir: pathToFileURL(`${out}/`), logger: { info() {}, warn() {} } });
  const built = readFileSync(join(deck, "index.html"), "utf8");
  const [first] = loadSlides();
  assert.ok(built.includes(`https://github.github.com/gh-aw/cracktro/#${first.id}`));
  assert.ok(built.includes(`#${first.id}  ${first.heading}`));
  const window = {};
  runInNewContext(readFileSync(join(deck, "captions.js"), "utf8"), { window });
  assert.equal(window.CracktroCaptions.reading[first.id].heading, first.heading);
  assert.equal(window.CracktroCaptions.reading[first.id].summary, first.summary);
  assert.deepEqual(Array.from(window.CracktroCaptions.scripts[first.id]), first.captions);
});
