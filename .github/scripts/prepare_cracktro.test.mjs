import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";
import { promisify } from "node:util";
import { runInNewContext } from "node:vm";
import { ensureCracktro, loadCracktroMetadata, prepareCracktro, stageRelease } from "./prepare_cracktro.mjs";

const DECK = new URL("../../docs/public/cracktro/", import.meta.url);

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
  const publicDir = temporaryDirectory(t);
  const deck = join(publicDir, "cracktro");
  const skill = ensureCracktro();
  prepareCracktro(skill, publicDir);
  const { runtimeRelease } = await import(pathToFileURL(join(skill, "release.mjs")).href);
  const layout = readFileSync(new URL("../cracktro.md", import.meta.url), "utf8");
  assert.deepEqual(runtimeRelease(readFileSync(join(deck, "runtime.js"), "utf8")), { repo: "githubnext/cracktro", tag: /^release: (.+)$/m.exec(layout)[1] });
  for (const file of [
    "runtime.d.ts",
    "protocol.js",
    "measurements.js",
    "sim.js",
    "pipeline.js",
    "plot.js",
    "pdf.js",
    "debug.js",
    "diagnose.js",
    "fonts/MonaspaceNeonVF.woff",
    "fonts/MonaspaceNeonVF.pdf.json",
    "assets/avatars/mona.jpg",
    "assets/avatars/ducky.jpg",
  ]) {
    assert.deepEqual(readFileSync(join(deck, file)), readFileSync(join(skill, "engine", file)), file);
  }
  assert.deepEqual(readFileSync(join(deck, "cracktro-LICENSE.txt")), readFileSync(join(skill, "LICENSE")));
  assert.ok(!existsSync(join(deck, "fonts/MonaSansVF.woff2")));
  assert.deepEqual(readFileSync(join(publicDir, "fonts/MonaSansVF.pdf.json")), readFileSync(join(skill, "engine/fonts/MonaSansVF.pdf.json")));
  assert.ok(existsSync(new URL("../../docs/public/fonts/MonaSansVF.woff2", import.meta.url)));
  assert.ok(!existsSync(join(deck, "SKILL.md")));
});

test("Fuzzy schedules compares identical workloads under different arrival patterns and capacities", { timeout: 10000 }, async t => {
  const skill = ensureCracktro();
  const { CracktroSim, nodeWorker } = await import(pathToFileURL(join(skill, "sim.mjs")).href);
  // Mirrors docs/public/cracktro/deck/runner-queue-simulation.js: a release stage hands 12 four-minute runs to the runner pool.
  const timeline = async (releaseWorkers, slots) => {
    const spec = CracktroSim.pipeline({
      stages: [
        { name: "Release", serviceTime: 1, workers: releaseWorkers },
        { name: "Runners", serviceTime: 4 },
      ],
    });
    const sim = CracktroSim.create({ ...spec, delivery: { mode: "queue" }, worker: nodeWorker(join(skill, "engine/pipeline.js")) });
    t.after(() => sim.close());
    await sim.ready;
    await sim.call("SetWorkers", { name: "Runners", workers: slots });
    await sim.call("Inject", { count: 12 });
    const waiting = [];
    for (let minute = 0; minute <= 48; minute++) {
      const time = minute + 1;
      let off;
      const state = new Promise(resolve => {
        off = sim.subscribe(s => s.runId === sim.runId && s.position.time === time && resolve(s.state));
      });
      await sim.seek({ time });
      waiting.push((await state).stages[1].queued);
      off();
    }
    return waiting;
  };

  const fixed = await timeline(12, 4);
  assert.deepEqual(fixed.slice(0, 9), [8, 8, 8, 8, 4, 4, 4, 4, 0], "completed runs free slots before queued runs start");
  assert.equal(Math.max(...(await timeline(1, 4))), 0);

  const constrainedFixed = await timeline(12, 3);
  const constrainedStaggered = await timeline(1, 3);
  assert.equal(Math.max(...constrainedFixed), 9);
  assert.equal(Math.max(...constrainedStaggered), 3);
  assert.equal(constrainedFixed.at(-1), 0);
  assert.equal(constrainedStaggered.at(-1), 0);

  assert.equal(Math.max(...(await timeline(12, 12)), ...(await timeline(1, 12))), 0);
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

test("the HTML loads exactly one module per authored slide, in story order before deck.js", async () => {
  const {
    slides: { loadSlides },
  } = await loadCracktroMetadata();
  const authored = loadSlides()
    .filter(slide => !slide.summary.startsWith("Band header ("))
    .map(slide => slide.id);
  const html = readFileSync(new URL("index.html", DECK), "utf8");
  const scripts = Array.from(html.matchAll(/<script defer src="\.\/(runtime\.js|measurements\.js|deck\/[\w-]+\.js|deck\.js)"><\/script>/g), match => match[1]);
  assert.deepEqual(scripts, ["runtime.js", "measurements.js", ...authored.map(id => `deck/${id}.js`), "deck.js"]);
  assert.deepEqual(readdirSync(new URL("deck/", DECK)).sort(), authored.map(id => `${id}.js`).sort());

  for (const id of authored) {
    const registrations = [];
    const window = { CracktroDeck: { slide: slide => registrations.push(slide) } };
    runInNewContext(readFileSync(new URL(`deck/${id}.js`, DECK), "utf8"), { window });
    assert.deepEqual(
      registrations.map(slide => slide.id),
      [id]
    );
    assert.equal(typeof registrations[0].build, "function", id);
  }
});

test("the recorded voice track matches the published captions", async () => {
  const {
    slides: { captionHash, loadSlides },
    readVoiceFingerprint,
  } = await loadCracktroMetadata();
  const window = {};
  runInNewContext(readFileSync(new URL("voice/index.js", DECK), "utf8"), { window });
  const voice = window.CracktroVoice;
  const slides = loadSlides();
  // The existing Qwen3-TTS recordings predate the switch to Kokoro in v0.5.5.
  const legacyQwenFingerprint = "306b19ecd382";
  assert.ok([legacyQwenFingerprint, readVoiceFingerprint().fingerprint].includes(voice.config), `unrecognized voice config ${voice.config}`);
  assert.deepEqual(
    Object.keys(voice.slides),
    slides.map(slide => slide.id)
  );
  assert.deepEqual(readdirSync(new URL("voice/", DECK)).sort(), ["index.js", ...slides.map(slide => `${slide.id}.webm`)].sort());
  for (const { id, captions } of slides) {
    const [hash, duration] = voice.slides[id];
    assert.equal(hash, captionHash(captions), id);
    assert.ok(Number.isFinite(duration) && duration > 0, id);
    const { size } = statSync(new URL(`voice/${id}.webm`, DECK));
    assert.ok(size > 0 && size / (duration / 60) < 400 * 1024, id);
  }
});
