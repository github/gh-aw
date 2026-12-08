import assert from "node:assert/strict";
import { copyFile, mkdir, mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { runInNewContext } from "node:vm";
import { test } from "node:test";
import cracktroMetadata from "../../.agents/skills/cracktro/build/integration.js";
import { loadLayout } from "../../.agents/skills/cracktro/build/layout.js";
import { loadSlides } from "../../.agents/skills/cracktro/build/slides.js";
import { ENGINE, ENGINE_DIR, loaderHead, loaderBody } from "../../.agents/skills/cracktro/scaffold.mjs";

const layout = loadLayout();

test("publishes JSON-LD, the slide index, and captions from the gh-aw slide list", async t => {
  const dist = await mkdtemp(join(tmpdir(), "gh-aw-cracktro-build-"));
  t.after(() => rm(dist, { recursive: true, force: true }));
  const deck = join(dist, layout.page);
  await mkdir(deck, { recursive: true });
  await copyFile(join(layout.deck, "index.html"), join(deck, "index.html"));
  const integration = cracktroMetadata();
  const root = new URL("../", layout.url);
  integration.hooks["astro:config:setup"]({
    config: { publicDir: pathToFileURL(layout.serve + "/"), base: root.pathname, site: root.origin },
    updateConfig() {},
  });
  await integration.hooks["astro:build:done"]({
    dir: pathToFileURL(dist + "/"),
    logger: { info() {} },
  });
  const html = await readFile(join(deck, "index.html"), "utf8");
  const jsonLd = [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].map(match => JSON.parse(match[1])).find(value => value["@type"] === "PresentationDigitalDocument");
  const slides = loadSlides();
  assert.deepEqual(
    jsonLd.hasPart.map(part => part.url.split("#")[1]),
    slides.map(slide => slide.id)
  );
  const slideIndex = html.split("@slide-index-begin")[1].split("@slide-index-end")[0];
  for (const { id, heading } of slides) assert.ok(slideIndex.includes(`#${id}  ${heading}`), id);
  const window = {};
  runInNewContext(await readFile(join(deck, "captions.js"), "utf8"), { window });
  assert.deepEqual(JSON.parse(JSON.stringify(window.CracktroCaptions.scripts)), Object.fromEntries(slides.map(slide => [slide.id, slide.captions])));
});

test("the standalone deck ships the pinned runtime and scaffold settings", async () => {
  const page = await readFile(join(layout.deck, "index.html"), "utf8");
  const title = /<p class="ld-title">([^<]+)<\/p>/.exec(page)[1];
  const home = /<p class="ld-error">[^<]*<a href="([^"]*)"/.exec(page)[1];
  assert.ok(page.includes(loaderHead));
  assert.ok(page.includes(loaderBody(title, home)));
  assert.ok(page.indexOf('id="cracktro-loader"') < page.indexOf("<script defer src="));
  for (const key of ["people", "engines"]) {
    assert.ok(page.includes(`<meta name="cracktro-${key}" content="${layout[key]}">`), key);
  }
  for (const path of ENGINE) {
    const checkedIn = path.startsWith("fonts/MonaSans") ? layout.serve : layout.deck;
    assert.deepEqual(await readFile(join(checkedIn, path)), await readFile(join(ENGINE_DIR, path)), path);
  }
});
