import { test } from "node:test";
import assert from "node:assert/strict";
import { execFile, execFileSync } from "node:child_process";
import { existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { runInNewContext } from "node:vm";
import { ENGINE, ENGINE_DIR, stageEngine } from "./engine.mjs";
import { LAYOUT, loaderBody, loaderHead, readLayout, starterDeck, starterIndex, starterSlides, syncMeta, syncPeopleMeta } from "./scaffold.mjs";
import { loadLayout } from "./build/layout.js";
import { parseSlides } from "./build/slides.js";

const ROOT = fileURLToPath(new URL("../../../", import.meta.url));
const SCAFFOLD = fileURLToPath(new URL("./scaffold.mjs", import.meta.url));
const SKILL = fileURLToPath(new URL("./", import.meta.url));

test("scaffold writes a valid starter deck and keeps existing talk files", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-scaffold-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--dir", "deck", "--title", "My <talk>"], { cwd: dir, encoding: "utf8" });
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
  for (const file of ENGINE) assert.deepEqual(readFileSync(join(dir, "deck", file)), readFileSync(join(ENGINE_DIR, file)), file);
  writeFileSync(join(dir, "deck/deck.js"), "// my talk\n");
  assert.match(run(), /new: none/);
  assert.equal(readFileSync(join(dir, "deck/deck.js"), "utf8"), "// my talk\n");
  assert.equal(parseSlides(starterSlides("Talk"))[0].heading, "Talk");
});

const ENGINE_MJS = fileURLToPath(new URL("./engine.mjs", import.meta.url));
const FAKE_FILES = ["runtime.js", "fonts/x.woff"];
const fakeFill = tag => dir => {
  for (const file of FAKE_FILES) {
    mkdirSync(dirname(join(dir, file)), { recursive: true });
    writeFileSync(join(dir, file), tag.repeat(1 << 16));
  }
};
const assertEngine = (root, revision, tag) => {
  assert.ok(lstatSync(join(root, "engine")).isSymbolicLink());
  assert.equal(realpathSync(join(root, "engine")), realpathSync(join(root, ".engine-releases", revision)));
  const stamps = readdirSync(join(root, "engine")).filter(name => name.startsWith(".release-"));
  assert.deepEqual(stamps, [`.release-${revision}`]);
  for (const file of FAKE_FILES) assert.equal(readFileSync(join(root, "engine", file), "utf8"), tag.repeat(1 << 16), file);
  const leftovers = readdirSync(root).filter(name => name.startsWith(".engine-") && name !== ".engine-releases");
  assert.deepEqual(leftovers, []);
};

test("concurrent engine staging publishes one complete release and migrates the legacy directory", { skip: process.platform === "win32" }, async t => {
  const root = mkdtempSync(join(tmpdir(), "cracktro-engine-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const A = "a".repeat(40);
  // Legacy layout: a real engine/ directory whose stamp claims A but whose files are stale.
  mkdirSync(join(root, "engine", "fonts"), { recursive: true });
  writeFileSync(join(root, "engine", `.release-${A}`), "");
  for (const file of FAKE_FILES) writeFileSync(join(root, "engine", file), "stale");
  const script = `import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { stageEngine } from ${JSON.stringify(pathToFileURL(ENGINE_MJS).href)};
const files = ${JSON.stringify(FAKE_FILES)};
process.stdout.write(stageEngine(process.argv[1], ${JSON.stringify(A)}, dir => {
  for (const f of files) {
    mkdirSync(dirname(join(dir, f)), { recursive: true });
    writeFileSync(join(dir, f), "A".repeat(1 << 16));
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 50);
  }
}, files));`;
  const run = () => new Promise((done, fail) => execFile("node", ["--input-type=module", "-e", script, root], (err, out, errOut) => (err ? fail(new Error(errOut || err.message)) : done(out))));
  const outs = await Promise.all(Array.from({ length: 8 }, run));
  assert.equal(new Set(outs).size, 1);
  assertEngine(root, A, "A");
  assert.deepEqual(readdirSync(join(root, ".engine-releases")), [A]);
});

test("switching engine pins A -> B -> A never reuses another revision's files", t => {
  const root = mkdtempSync(join(tmpdir(), "cracktro-engine-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const A = "a".repeat(40);
  const B = "b".repeat(40);
  const fills = [];
  const fill = tag => dir => {
    fills.push(tag);
    fakeFill(tag)(dir);
  };
  const stage = (revision, tag) => stageEngine(root, revision, fill(tag), FAKE_FILES);
  const engineA = stage(A, "A");
  assertEngine(root, A, "A");
  stage(A, "A");
  assert.deepEqual(fills, ["A"], "a complete release is reused for the same pin");
  stage(B, "B");
  assertEngine(root, B, "B");
  for (const file of FAKE_FILES) assert.equal(readFileSync(join(engineA, file), "utf8"), "A".repeat(1 << 16), file);
  assert.equal(stage(A, "A"), engineA);
  assertEngine(root, A, "A");
  assert.deepEqual(fills, ["A", "B"], "rolling back reuses only A's own complete cache");
});

test("an incomplete install leaves the current engine intact and can be retried", t => {
  const root = mkdtempSync(join(tmpdir(), "cracktro-engine-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const A = "a".repeat(40);
  const B = "b".repeat(40);
  stageEngine(root, A, fakeFill("A"), FAKE_FILES);
  assert.throws(() => stageEngine(root, B, dir => writeFileSync(join(dir, FAKE_FILES[0]), "partial"), FAKE_FILES), /did not stage all required files/);
  assertEngine(root, A, "A");
  assert.deepEqual(readdirSync(join(root, ".engine-releases")), [A]);
  stageEngine(root, B, fakeFill("B"), FAKE_FILES);
  assertEngine(root, B, "B");
});

test("scaffold defaults the starter title to the repository name", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-default-title-"));
  execFileSync("node", [SCAFFOLD, "--dir", "deck"], {
    cwd: dir,
    encoding: "utf8",
    env: { ...process.env, REPO: "octo/sample-project" },
  });
  assert.match(readFileSync(join(dir, "deck/index.html"), "utf8"), /<title>sample-project<\/title>/);
  assert.match(readFileSync(join(dir, "deck/deck.js"), "utf8"), /const TITLE = "sample-project";/);
  assert.equal(parseSlides(readFileSync(join(dir, "deck/slides.md"), "utf8"))[0].heading, "sample-project");
});

test("readLayout parses front matter keys", () => {
  const md = "---\ndeck: site/static/talk  # deck dir\nslides: '.github/talk/slides.md'\nurl:\n---\n# Layout\ndeck: ignored\n";
  assert.deepEqual(readLayout(md), { deck: "site/static/talk", slides: ".github/talk/slides.md" });
  assert.deepEqual(readLayout("# no front matter"), {});
  assert.equal(readLayout(readFileSync(join(ROOT, LAYOUT), "utf8")).deck, "docs/public/cracktro");
});

test("scaffold follows the layout file and refuses to guess without one", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-layout-"));
  const run = () => execFileSync("node", [SCAFFOLD, "--title", "T"], { cwd: dir, encoding: "utf8", stdio: "pipe" });
  assert.throws(run, /setup\.md/);
  mkdirSync(join(dir, ".github"));
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nslides: .github/talk/slides.md\nserve: site/static\n---\n");
  const out = run();
  assert.match(out, /--directory site\/static .*\/talk\/$/m);
  assert.ok(existsSync(join(dir, "site/static/talk/runtime.js")));
  assert.ok(existsSync(join(dir, ".github/talk/slides.md")));
  assert.ok(!existsSync(join(dir, "site/static/talk/slides.md")));
});

test("loadLayout resolves deck, slides, serve and page against the repository root", () => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-load-layout-"));
  mkdirSync(join(dir, ".github"));
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nserve: site/static\nurl: https://example.com/talk/\n---\n");
  assert.deepEqual(loadLayout(dir), {
    root: dir,
    deck: join(dir, "site/static/talk"),
    slides: join(dir, "site/static/talk/slides.md"),
    serve: join(dir, "site/static"),
    page: "talk/",
    url: "https://example.com/talk/",
    people: "mascots",
    engines: "workflow",
    visualization: "editorial",
  });
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nserve: site/static\nvisualization: experimental # thresholds\n---\n");
  assert.equal(loadLayout(dir).visualization, "experimental");
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nserve: site/static\nvisualization: fancy\n---\n");
  assert.throws(() => loadLayout(dir), /layout visualization "fancy" is not one of analytical, editorial, experimental/);
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nserve: site/static\npeople: github\n---\n");
  assert.equal(loadLayout(dir).people, "github");
  writeFileSync(join(dir, LAYOUT), "---\ndeck: site/static/talk\nserve: site/static\npeople: logins\n---\n");
  assert.throws(() => loadLayout(dir), /people "logins" is not one of mascots, github/);
  writeFileSync(join(dir, LAYOUT), "---\ndeck: talk\nserve: site\n---\n");
  assert.throws(() => loadLayout(dir), /not inside serve/);
  const { slides } = loadLayout(ROOT);
  const fm = readLayout(readFileSync(join(ROOT, LAYOUT), "utf8"));
  assert.equal(slides, fm.slides ? resolve(ROOT, fm.slides) : join(resolve(ROOT, fm.deck), "slides.md"), "the layout resolves the slides file its front matter names");
  assert.ok(existsSync(slides), "the repository layout names an existing slides file");
  assert.ok(relative(SKILL, slides).startsWith(".."), "the slides file lives outside the skill, which ships no talk content");
});

// The layout's people mode reaches the runtime (aw.people, aw.who) through the deck page's cracktro-people meta.
test("scaffold mirrors the layout's people mode into the deck page", () => {
  assert.match(starterIndex("T"), /<meta name="cracktro-people" content="mascots">/);
  const dir = mkdtempSync(join(tmpdir(), "cracktro-people-"));
  mkdirSync(join(dir, ".github"));
  const index = join(dir, "talk/index.html");
  const run = people => {
    writeFileSync(join(dir, LAYOUT), `---\ndeck: talk\n${people ? `people: ${people}\n` : ""}---\n`);
    execFileSync("node", [SCAFFOLD, "--title", "T"], { cwd: dir, encoding: "utf8", stdio: "pipe" });
    return readFileSync(index, "utf8").match(/<meta name="cracktro-people" content="([^"]*)">/g);
  };
  assert.deepEqual(run(""), ['<meta name="cracktro-people" content="mascots">']);
  assert.deepEqual(run("github"), ['<meta name="cracktro-people" content="github">']);
  writeFileSync(index, readFileSync(index, "utf8").replace(/\s*<meta name="cracktro-people"[^>]*>/, ""));
  assert.deepEqual(run("mascots"), ['<meta name="cracktro-people" content="mascots">']);
  assert.equal(syncPeopleMeta('<meta charset="utf-8">', "github"), '<meta charset="utf-8">\n<meta name="cracktro-people" content="github">\n');
  const { deck, people } = loadLayout(ROOT);
  assert.match(readFileSync(join(deck, "index.html"), "utf8"), new RegExp(`<meta name="cracktro-people" content="${people}">`), "index.html must carry the layout's people mode");
});

// The layout's engines mode reaches aw.pickEngine through the cracktro-engines meta: workflow (default) or random.
test("scaffold mirrors the layout's engines mode into the deck page", () => {
  assert.match(starterIndex("T"), /<meta name="cracktro-engines" content="workflow">/);
  const dir = mkdtempSync(join(tmpdir(), "cracktro-engines-"));
  mkdirSync(join(dir, ".github"));
  const index = join(dir, "talk/index.html");
  const run = engines => {
    writeFileSync(join(dir, LAYOUT), `---\ndeck: talk\n${engines ? `engines: ${engines}\n` : ""}---\n`);
    execFileSync("node", [SCAFFOLD, "--title", "T"], { cwd: dir, encoding: "utf8", stdio: "pipe" });
    return readFileSync(index, "utf8").match(/<meta name="cracktro-engines" content="([^"]*)">/g);
  };
  assert.deepEqual(run(""), ['<meta name="cracktro-engines" content="workflow">']);
  assert.deepEqual(run("random"), ['<meta name="cracktro-engines" content="random">']);
  writeFileSync(index, readFileSync(index, "utf8").replace(/\s*<meta name="cracktro-engines"[^>]*>/, ""));
  assert.deepEqual(run("workflow"), ['<meta name="cracktro-engines" content="workflow">']);
  assert.equal(syncMeta('<meta charset="utf-8">', "engines", "random"), '<meta charset="utf-8">\n<meta name="cracktro-engines" content="random">\n');
  writeFileSync(join(dir, LAYOUT), "---\ndeck: talk\nengines: shuffle\n---\n");
  assert.throws(() => loadLayout(dir), /engines "shuffle" is not one of workflow, random/);
  const { deck, engines } = loadLayout(ROOT);
  assert.equal(engines, "random");
  assert.match(readFileSync(join(deck, "index.html"), "utf8"), new RegExp(`<meta name="cracktro-engines" content="${engines}">`), "index.html must carry the layout's engines mode");
});

// The loader must paint before any script runs: inline, ahead of deferred scripts, and identical to the scaffold's.
test("deck pages paint the first-paint loader before deferred scripts", () => {
  const starter = starterIndex("My <talk>");
  const { deck } = loadLayout(ROOT);
  const page = readFileSync(join(deck, "index.html"), "utf8");
  for (const html of [starter, page]) {
    const at = html.indexOf('<div id="cracktro-loader"');
    assert.ok(at > 0 && html.includes(loaderHead), "loader markup and styles");
    assert.ok(at < html.indexOf("<script defer src="), "loader comes before the scripts");
    assert.doesNotMatch(html, /<script src=/, "classic scripts must be deferred so the loader paints first");
  }
  assert.ok(starter.includes(loaderBody("My <talk>")));
  const title = /<p class="ld-title">([^<]*)<\/p>/
    .exec(page)[1]
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&amp;/g, "&");
  const home = /<p class="ld-error">[^<]*<a href="([^"]*)"/.exec(page)?.[1] ?? "";
  assert.ok(page.includes(loaderBody(title, home)), "index.html loader differs from scaffold.mjs loaderBody; edit both");
});

test("the deck serves the pinned release assets locally and reuses the site's Mona Sans", () => {
  const { deck, serve } = loadLayout(ROOT);
  for (const file of ENGINE) {
    const copy = join(file.startsWith("fonts/MonaSans") ? serve : deck, file);
    assert.deepEqual(readFileSync(copy), readFileSync(join(ENGINE_DIR, file)), copy);
  }
});

class TestElement {
  constructor(tag, attrs = {}, children = []) {
    this.tag = tag;
    this.attrs = { ...attrs };
    this.dataset = {};
    this.children = children.flat(Infinity).filter(child => child != null);
    const classes = new Set((attrs.class || "").split(/\s+/).filter(Boolean));
    this.classList = {
      contains: name => classes.has(name),
      toggle: (name, enabled) => (enabled ? classes.add(name) : classes.delete(name)),
    };
  }
  setAttribute(name, value) {
    this.attrs[name] = String(value);
  }
  getAttribute(name) {
    return this.attrs[name];
  }
  descendants() {
    return this.children.flatMap(child => (child instanceof TestElement ? [child, ...child.descendants()] : []));
  }
  querySelectorAll(selector) {
    assert.equal(selector, "[data-at]");
    return this.descendants().filter(child => child.getAttribute("data-at") !== undefined);
  }
  get textContent() {
    return this.children.map(child => (child instanceof TestElement ? child.textContent : String(child))).join("");
  }
}

function loadStarter(reducedMotion = false, testSound = {}) {
  let config;
  const aw = { agent: () => "", maintainer: () => "", crew: () => ({ el: new TestElement("div"), reset() {}, tick() {} }) };
  const api = { synth: () => testSound, create: value => (config = value), reducedMotion: () => reducedMotion, aw };
  runInNewContext(starterDeck("Test"), {
    window: { CracktroDeck: api },
    CracktroDeck: api,
    document: { createElementNS: (_namespace, tag) => new TestElement(tag) },
  });
  return config.slides({
    h: (tag, attrs, ...children) => new TestElement(tag, attrs, children),
    letters: text => text,
    resetIndex: () => {},
  });
}

test("starter chart builds an honest, accessible data story and supports reduced motion", () => {
  const slide = loadStarter().find(item => item.id === "feature-data-story");
  const nodes = slide.el.descendants();
  const chart = nodes.find(node => node.classList.contains("ct-chart"));
  const bars = nodes.filter(node => node.classList.contains("ct-chart-bar"));
  const lines = nodes.filter(node => node.classList.contains("ct-chart-line"));
  assert.deepEqual(
    bars.map(bar => Number(bar.textContent)),
    [3, 4, 5, 5, 6, 7, 8, 14]
  );
  slide.enter(1);
  assert.match(chart.getAttribute("aria-label"), /Illustrative.*zero to 16/);
  assert.ok(lines.every(line => !line.classList.contains("on")));
  slide.onNext();
  assert.match(chart.getAttribute("aria-label"), /fictional reference is 8 minutes/);
  assert.ok(lines[0].classList.contains("on"));
  slide.onNext();
  assert.match(chart.getAttribute("aria-label"), /median is 5\.5 minutes/);
  slide.onNext();
  assert.match(chart.getAttribute("aria-label"), /14 minutes, 6 above/);
  assert.ok(bars[7].classList.contains("focus"));
  assert.equal(slide.onNext(), false);
  slide.onPrev();
  assert.ok(!bars[7].classList.contains("focus"));

  const still = loadStarter(true).find(item => item.id === "feature-data-story");
  still.enter(1);
  assert.equal(still.el.dataset.step, "3");
});

test("starter visualization demo morphs one dataset through three recorded concepts", () => {
  const slide = loadStarter().find(item => item.id === "feature-visual-concepts");
  const nodes = slide.el.descendants();
  const view = nodes.find(node => node.classList.contains("ct-vz"));
  const units = nodes.filter(node => node.classList.contains("ct-vz-u"));
  assert.equal(units.length, 52, "one unit per minute of the eight runs");
  assert.equal(units.filter(node => node.classList.contains("hot")).length, 14);
  slide.enter(1);
  const seen = [[view.getAttribute("data-view"), view.getAttribute("aria-label")]];
  while (slide.onNext()) seen.push([view.getAttribute("data-view"), view.getAttribute("aria-label")]);
  assert.deepEqual(
    seen.map(([v]) => v),
    ["bar", "dot", "unit", "unit"]
  );
  assert.match(seen[1][1], /strip plot.*six minutes past the next/);
  assert.match(seen[2][1], /52 squares.*27% of all run time/);
  const record = parseSlides(starterSlides("Talk")).find(item => item.id === "feature-visual-concepts").visualization;
  assert.equal(record.status, "classified");
  assert.deepEqual(record.techniques, ["bar-chart", "strip-plot", "unit-chart"]);
  for (const technique of record.techniques) assert.match(slide.el.textContent, new RegExp(technique));
  const still = loadStarter(true).find(item => item.id === "feature-visual-concepts");
  still.enter(1);
  assert.equal(still.el.dataset.step, "3");
});

test("starter data example reveals matching source rows and cards", () => {
  const slide = loadStarter().find(item => item.id === "data-driven-augmentation");
  const nodes = slide.el.descendants();
  const rows = nodes.filter(node => node.classList.contains("ct-code-line"));
  const cards = nodes.filter(node => node.classList.contains("ct-data-items"))[0].children;
  slide.enter(1);
  for (let i = 0; i < cards.length; i++) {
    assert.match(rows[i].textContent, new RegExp(cards[i].children[1].textContent));
    slide.onNext();
    assert.ok(rows[i].classList.contains("on"));
    assert.ok(cards[i].classList.contains("on"));
    if (i + 1 < cards.length) assert.ok(!cards[i + 1].classList.contains("on"));
  }
  slide.onPrev();
  assert.ok(!rows[2].classList.contains("on"));
  assert.ok(!cards[2].classList.contains("on"));
});

test("sound demo reopens its cue window before playing a reveal", () => {
  const calls = [];
  const sound = {
    muted: false,
    touch: () => calls.push("touch"),
    chime: () => calls.push("chime"),
    chord: () => calls.push("chord"),
    sweep: () => calls.push("sweep"),
  };
  const slide = loadStarter(false, sound).find(item => item.id === "sound-is-data");
  slide.enter(1);
  assert.equal(slide.onNext(), true);
  assert.deepEqual(calls, ["touch", "chime"]);
});
