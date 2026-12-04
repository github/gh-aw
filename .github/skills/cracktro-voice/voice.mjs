#!/usr/bin/env node
// Generated voice track for the cracktro kiosk voice (V): one WebM/Opus file per slide, docs/public/cracktro/voice/<id>.webm,
// plus the lookup table voice/index.js (window.CracktroVoice) mapping each slide id to [caption hash, duration s].
// The runtime plays a slide's file only when its hash matches the slide's current captions, else falls back to
// browser speech synthesis, so a stale track never speaks the wrong words. A caption edit regenerates one file.
//
// Run from the repository root:
//   node .github/skills/cracktro-voice/voice.mjs check              # dependency-free sync report; exit 1 when stale
//   node .github/skills/cracktro-voice/voice.mjs build --python PATH [--force] [--slides a,b] [--jobs N] [--threads N] [--device D] [--deps DIR] [--cache DIR] [--ffmpeg PATH]
//   node .github/skills/cracktro-voice/voice.mjs voices --python PATH [--personas a,b] [--force] [--seeds 1,2,3,4 [--out DIR]] [--threads N] [--device D]
// build first regenerates any persona reference clip (voices/<id>.flac) whose voice.json description, refText or
// designSeed changed (voices regenerates only those; --seeds only auditions candidates), then the stale slides.
// Both run the Qwen3-TTS worker voice.py in a Python venv; build also needs ffmpeg-static (see SKILL.md for setup);
// synthesized caption turns are cached in --cache.
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { availableParallelism, tmpdir } from "node:os";
import { dirname, isAbsolute, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

// The checkout being voiced: git top level of the working directory, never this file's install location.
const ROOT = (() => {
  try {
    return execFileSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  } catch {
    return process.cwd();
  }
})();
const PUBLIC = join(ROOT, "docs/public");
const VOICE_DIR = join(PUBLIC, "cracktro/voice");
const TABLE = join(VOICE_DIR, "index.js");
const CONFIG_FILE = fileURLToPath(new URL("./voice.json", import.meta.url));
const { loadSlides, captionHash } = await import(pathToFileURL(join(ROOT, "docs/src/lib/cracktro/slides.js")).href);
const { voiceFingerprint } = await import(pathToFileURL(join(ROOT, "docs/src/lib/cracktro/voiceFingerprint.js")).href);

const CONFIG_TEXT = readFileSync(CONFIG_FILE, "utf8");
const CONFIG = JSON.parse(CONFIG_TEXT);
const VOICES_INDEX = join(dirname(CONFIG_FILE), "voices/index.json");
const sha256 = buf => createHash("sha256").update(buf).digest("hex");
// Persona reference clips define the cloned voices, so their bytes are part of every clip's identity.
// They are regenerated (never hand-edited) from the persona's design inputs; voices/index.json records which.
let REFS, FINGERPRINT;
// Any change to voices, reference clips, timing, encoding or lexicon changes FINGERPRINT and invalidates every slide file.
function loadRefs() {
  ({ refs: REFS, fingerprint: FINGERPRINT } = voiceFingerprint(CONFIG, dirname(CONFIG_FILE)));
}
loadRefs();

// Everything that determines a persona's designed reference clip.
const designKey = p => {
  const { runtime, designModel, revisions, dtype, language } = CONFIG.engine;
  return sha256(JSON.stringify([runtime, designModel, revisions?.[designModel], dtype, language, p.description, p.refText, p.designSeed])).slice(0, 12);
};
const readVoicesIndex = () => (existsSync(VOICES_INDEX) ? JSON.parse(readFileSync(VOICES_INDEX, "utf8")) : {});

// Personas whose reference clip is missing, or no longer matches its description, refText, designSeed or design model.
export function staleVoices() {
  const index = readVoicesIndex();
  return CONFIG.personas.flatMap(p => {
    const e = index[p.id];
    if (REFS[p.id].sha === "missing") return [[p, `${p.ref}: missing`]];
    if (!e || e.design !== designKey(p)) return [[p, `${p.ref}: description, refText, designSeed or design model changed since it was designed`]];
    if (e.sha !== REFS[p.id].sha) return [[p, `${p.ref}: file differs from the designed clip`]];
    return [];
  });
}

export const voiceFile = id => join(VOICE_DIR, `${id}.webm`);

export function readTable(file = TABLE) {
  if (!existsSync(file)) return { version: CONFIG.version, config: "", slides: {} };
  const scope = {};
  new Function("window", readFileSync(file, "utf8"))(scope);
  return scope.CracktroVoice;
}

// Sync report: slides missing or stale in the table, entries for removed slides, missing or orphan files.
export function check(slides = loadSlides(), table = readTable()) {
  const problems = staleVoices().map(([, why]) => `${why}: regenerate it`);
  if (table.config !== FINGERPRINT) problems.push(`voice.json changed (table ${table.config || "none"}, config ${FINGERPRINT}): rebuild every slide`);
  const ids = new Set(slides.map(s => s.id));
  for (const s of slides) {
    const e = table.slides[s.id];
    if (!e) problems.push(`#${s.id}: no voice file in the table`);
    else if (e[0] !== captionHash(s.captions)) problems.push(`#${s.id}: captions changed since its voice was generated`);
    else if (!existsSync(voiceFile(s.id))) problems.push(`#${s.id}: missing voice/${s.id}.webm`);
    else if (!(e[1] > 0)) problems.push(`#${s.id}: bad duration ${e[1]}`);
  }
  for (const id of Object.keys(table.slides)) if (!ids.has(id)) problems.push(`#${id}: entry for a removed slide`);
  if (existsSync(VOICE_DIR)) for (const f of readdirSync(VOICE_DIR)) if (f !== "index.js" && !(f.endsWith(".webm") && ids.has(f.slice(0, -5)))) problems.push(`voice/${f}: orphan file`);
  return problems;
}

// Text as spoken: lexicon substitutions (longest first, whole tokens) so acronyms and product names read correctly.
// Captions stay unchanged; only the synthesized text differs.
export function spoken(text, lexicon = CONFIG.lexicon) {
  const keys = Object.keys(lexicon).sort((a, b) => b.length - a.length);
  const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const re = new RegExp(`(?<![\\w-])(?:${keys.map(esc).join("|")})(?![\\w-])`, "g");
  return text.replace(re, m => lexicon[m]);
}

function wav(samples, rate) {
  const b = Buffer.alloc(44 + samples.length * 2);
  b.write("RIFF", 0);
  b.writeUInt32LE(36 + samples.length * 2, 4);
  b.write("WAVEfmt ", 8);
  b.writeUInt32LE(16, 16);
  b.writeUInt16LE(1, 20);
  b.writeUInt16LE(1, 22);
  b.writeUInt32LE(rate, 24);
  b.writeUInt32LE(rate * 2, 28);
  b.writeUInt16LE(2, 32);
  b.writeUInt16LE(16, 34);
  b.write("data", 36);
  b.writeUInt32LE(samples.length * 2, 40);
  for (let i = 0; i < samples.length; i++) b.writeInt16LE(Math.max(-32768, Math.min(32767, Math.round(samples[i] * 32767))), 44 + i * 2);
  return b;
}

// Decoded duration in seconds, read from ffmpeg's null-muxer progress (ffmpeg-static ships no ffprobe).
function decodedSeconds(ffmpeg, file) {
  const { stderr } = spawnSync(ffmpeg, ["-hide_banner", "-stats", "-i", file, "-f", "null", "-"], { encoding: "utf8" });
  const m = [...String(stderr).matchAll(/time=(\d+):(\d+):([\d.]+)/g)].pop();
  return m ? +m[1] * 3600 + +m[2] * 60 + +m[3] : NaN;
}

function ffmpegPath(o) {
  if (o.ffmpeg) return o.ffmpeg;
  const dir = resolve(o.deps);
  try {
    return createRequire(join(dir, "package.json"))("ffmpeg-static");
  } catch {
    throw new Error(`missing ffmpeg in ${dir}; run: npm install --prefix "${dir}" ffmpeg-static@5.3.0 (or pass --ffmpeg PATH)`);
  }
}

// A caption turn is synthesized whole, so the model phrases it as one utterance.
const clipKey = (text, p) =>
  createHash("sha256")
    .update(JSON.stringify([CONFIG.engine, p, REFS[p.id].sha, text]))
    .digest("hex");
const clipFile = (o, text, p) => join(resolve(o.cache), `${clipKey(text, p)}.f32`);

// Every [text, persona] clip a slide list needs, in order: one per caption turn, anchors alternating.
function clips(slides) {
  return slides.flatMap(s => s.captions.map((line, turn) => [spoken(line), CONFIG.personas[turn % CONFIG.personas.length]]));
}

// Fill the clip cache with N Qwen3-TTS worker processes (voice.py), each with its own model and a slice of the cores.
async function synthesize(o, slides) {
  const seen = new Set();
  const todo = clips(slides).filter(([t, p]) => {
    const k = clipKey(t, p);
    return !seen.has(k) && seen.add(k) && !existsSync(clipFile(o, t, p));
  });
  if (!todo.length) return;
  const missing = CONFIG.personas.filter(p => REFS[p.id].sha === "missing").map(p => p.ref);
  if (missing.length) throw new Error(`missing persona reference clips: ${missing.join(", ")}`);
  const jobs = Math.max(1, Math.min(+o.jobs, todo.length));
  const threads = o.threads || String(Math.max(1, Math.floor(availableParallelism() / jobs)));
  const cache = resolve(o.cache);
  mkdirSync(cache, { recursive: true });
  const personas = CONFIG.personas.map(p => ({ id: p.id, ref: REFS[p.id].file, refText: p.refText }));
  const t0 = Date.now();
  console.log(`synthesizing ${todo.length} turns with ${jobs} workers x ${threads} threads (${o.device})`);
  // Job specs go in a private 0700 directory, never the shared cache, so a pre-planted path cannot redirect the write.
  const dir = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "cracktro-voice-jobs-"));
  const children = [];
  const runs = [];
  let failure;
  // The first failure stops the surviving workers; it is reported only after all of them have exited.
  const fail = e => {
    failure ??= e;
    for (const c of children) if (c.exitCode === null && c.signalCode === null) c.kill("SIGTERM");
  };
  try {
    for (let k = 0; k < jobs; k++) {
      const spec = join(dir, `${k}.json`);
      const mine = todo.filter((_, i) => i % jobs === k).map(([text, p]) => ({ key: clipKey(text, p), text, persona: p.id }));
      writeFileSync(spec, JSON.stringify({ engine: CONFIG.engine, cache, personas, clips: mine }), { flag: "wx", mode: 0o600 });
      const child = spawn(o.python, [fileURLToPath(new URL("./voice.py", import.meta.url)), "synth", spec, `--threads=${threads}`, `--device=${o.device}`], { stdio: ["ignore", "inherit", "pipe"] });
      children.push(child);
      let err = "";
      child.stderr.on("data", d => {
        err = (err + d).slice(-4000);
        for (const line of String(d).split("\n")) if (line.startsWith("warning:")) console.warn(line);
      });
      child.on("error", e => fail(new Error(`cannot run ${o.python} (set --python to the Qwen3-TTS venv python): ${e.message}`)));
      runs.push(
        new Promise(done =>
          child.on("close", (code, signal) => {
            if (code !== 0) fail(new Error(`voice.py worker ${k} ${signal ? `killed by ${signal}` : `exited ${code}`}:\n${err}`));
            done();
          })
        )
      );
    }
  } catch (e) {
    fail(e);
  } finally {
    await Promise.all(runs);
    rmSync(dir, { recursive: true, force: true });
  }
  if (failure) throw failure;
  const left = todo.filter(([t, p]) => !existsSync(clipFile(o, t, p))).length;
  if (left) throw new Error(`${left} clips still missing after synthesis; rerun build (cached clips are kept)`);
  console.log(`synthesized in ${((Date.now() - t0) / 1000).toFixed(0)}s`);
}

const readClip = (o, text, p) => new Float32Array(new Uint8Array(readFileSync(clipFile(o, text, p))).buffer);

function runDesign(o, p, seeds, out, format) {
  const args = [fileURLToPath(new URL("./voice.py", import.meta.url)), "design", p.id, `--seeds=${seeds}`, `--out=${out}`, `--format=${format}`, `--device=${o.device}`];
  if (o.threads) args.push(`--threads=${o.threads}`);
  const r = spawnSync(o.python, args, { stdio: "inherit" });
  if (r.error) throw new Error(`cannot run ${o.python} (set --python to the Qwen3-TTS venv python): ${r.error.message}`);
  if (r.status) throw new Error(`voice.py design ${p.id} exited ${r.status}`);
}

// Regenerate reference clips from voice.json: stale personas by default, or the --personas list with --force.
// With --seeds, only audition: render one candidate per seed under --out and leave voices/ untouched.
function voices(o) {
  const want = o.personas ? new Set(o.personas.split(",").map(id => id.trim())) : null;
  const unknown = want ? [...want].filter(id => !CONFIG.personas.some(p => p.id === id)) : [];
  if (unknown.length) throw new Error(`unknown personas: ${unknown.join(", ")}`);
  if (o.seeds) {
    for (const p of CONFIG.personas) if (!want || want.has(p.id)) runDesign(o, p, o.seeds, resolve(o.out), "wav");
    console.log(`auditions in ${resolve(o.out)}; set the chosen designSeed in voice.json, then run build`);
    return 0;
  }
  const todo = o.force
    ? CONFIG.personas.filter(p => !want || want.has(p.id))
    : staleVoices()
        .map(([p]) => p)
        .filter(p => !want || want.has(p.id));
  if (!todo.length) return 0;
  const tmp = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "cracktro-voice-design-"));
  try {
    const index = readVoicesIndex();
    for (const p of todo) {
      console.log(`designing ${p.ref} from its description (seed ${p.designSeed})`);
      runDesign(o, p, String(p.designSeed), tmp, "flac");
      const file = REFS[p.id].file; // validated to stay under voices/
      mkdirSync(dirname(file), { recursive: true });
      renameSync(join(tmp, `${p.id}-${p.designSeed}.flac`), file);
      index[p.id] = { design: designKey(p), sha: sha256(readFileSync(file)) };
    }
    const ordered = Object.fromEntries(CONFIG.personas.filter(p => index[p.id]).map(p => [p.id, index[p.id]]));
    writeFileSync(VOICES_INDEX, `${JSON.stringify(ordered, null, 2)}\n`);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
  loadRefs();
  return 0;
}

async function build(o) {
  voices({ ...o, seeds: undefined, force: false, personas: undefined });
  const slides = loadSlides();
  const old = readTable();
  // A slide is current when the config, its caption hash and its file are unchanged.
  const want = o.slides ? new Set(o.slides.split(",").map(id => id.trim())) : null;
  const stale = slides.filter(s => (!want || want.has(s.id)) && (o.force || old.config !== FINGERPRINT || old.slides[s.id]?.[0] !== captionHash(s.captions) || !existsSync(voiceFile(s.id))));
  const table = { version: CONFIG.version, config: FINGERPRINT, slides: {} };
  if (old.config === FINGERPRINT) for (const s of slides) if (old.slides[s.id] && !stale.includes(s)) table.slides[s.id] = old.slides[s.id];
  console.log(`config ${FINGERPRINT}; ${slides.length} slides, ${stale.length} to generate`);

  if (stale.length) {
    mkdirSync(VOICE_DIR, { recursive: true });
    const ffmpeg = ffmpegPath(o);
    await synthesize(o, stale);
    const { personas, timing, encode } = CONFIG;
    const rate = CONFIG.engine.sampleRate;
    const silence = s => new Float32Array(Math.round(s * rate));
    // trim leading/trailing near-silence the model adds, so pauses come only from timing
    const trim = a => {
      let i = 0,
        j = a.length;
      while (i < j && Math.abs(a[i]) < 0.002) i++;
      while (j > i && Math.abs(a[j - 1]) < 0.002) j--;
      return a.subarray(Math.max(0, i - Math.round(0.02 * rate)), Math.min(a.length, j + Math.round(0.05 * rate)));
    };
    for (const s of stale) {
      const parts = [silence(timing.lead)];
      for (const [turn, line] of s.captions.entries()) {
        if (turn) parts.push(silence(timing.turn));
        parts.push(trim(readClip(o, spoken(line), personas[turn % personas.length])));
      }
      parts.push(silence(timing.tail));
      const all = new Float32Array(parts.reduce((n, p) => n + p.length, 0));
      let off = 0,
        sum = 0,
        n = 0,
        peak = 0;
      for (const p of parts) (all.set(p, off), (off += p.length));
      // one gain per slide: target RMS (dBFS) over speech, never past -1 dBFS peak, so every slide plays equally loud
      for (const x of all) if (Math.abs(x) > 0.01) ((sum += x * x), n++, (peak = Math.max(peak, Math.abs(x))));
      const gain = Math.min(10 ** (encode.loudness / 20) / Math.sqrt(sum / Math.max(1, n)), 10 ** (-1 / 20) / Math.max(peak, 1e-6));
      for (let i = 0; i < all.length; i++) all[i] *= gain;
      const tmp = join(resolve(o.cache), `${s.id}.${process.pid}.wav`);
      writeFileSync(tmp, wav(all, rate));
      const out = voiceFile(s.id);
      execFileSync(ffmpeg, [
        "-hide_banner",
        "-loglevel",
        "error",
        "-y",
        "-i",
        tmp,
        "-ac",
        "1",
        "-c:a",
        encode.codec,
        "-b:a",
        encode.bitrate,
        "-vbr",
        "on",
        "-application",
        encode.application,
        "-compression_level",
        "10",
        "-map_metadata",
        "-1",
        "-fflags",
        "+bitexact",
        "-flags:a",
        "+bitexact",
        "-f",
        "webm",
        out,
      ]);
      rmSync(tmp);
      const duration = +(all.length / rate).toFixed(3);
      const decoded = decodedSeconds(ffmpeg, out);
      if (!(Math.abs(decoded - duration) < 0.1)) throw new Error(`#${s.id}: encoded ${decoded}s, expected ${duration}s`);
      table.slides[s.id] = [captionHash(s.captions), duration];
      console.log(`#${s.id}: ${duration}s, ${(statSync(out).size / 1024).toFixed(0)} KiB`);
    }
  }
  // drop files of removed slides, write the table in deck order
  const ids = new Set(slides.map(s => s.id));
  if (existsSync(VOICE_DIR)) for (const f of readdirSync(VOICE_DIR)) if (f !== "index.js" && !(f.endsWith(".webm") && ids.has(f.slice(0, -5)))) rmSync(join(VOICE_DIR, f));
  const ordered = { version: table.version, config: table.config, slides: {} };
  for (const s of slides) if (table.slides[s.id]) ordered.slides[s.id] = table.slides[s.id];
  writeFileSync(
    TABLE,
    `// Generated by .github/skills/cracktro-voice/voice.mjs from slides.md Captions and voice.json; do not edit.\n// Synthetic speech: Qwen3-TTS (Apache-2.0). slides: id -> [caption hash, duration s] of voice/<id>.webm.\nwindow.CracktroVoice = ${JSON.stringify(ordered, null, 0).replace(/\],"/g, '],\n  "')};\n`
  );
  const problems = check(slides, ordered);
  problems.forEach(p => console.log(`stale: ${p}`));
  return problems.length ? 1 : 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const { values: o, positionals } = parseArgs({
    allowPositionals: true,
    options: {
      force: { type: "boolean", default: false },
      deps: { type: "string", default: join(process.env.TMPDIR || tmpdir(), "voicegen") },
      python: { type: "string" },
      device: { type: "string", default: "cpu" },
      cache: { type: "string", default: join(process.env.TMPDIR || tmpdir(), "cracktro-voice-cache") },
      ffmpeg: { type: "string" },
      jobs: { type: "string", default: String(Math.max(1, Math.min(3, Math.floor(availableParallelism() / 6)))) },
      threads: { type: "string" },
      slides: { type: "string" },
      personas: { type: "string" },
      seeds: { type: "string" },
      out: { type: "string", default: join(process.env.TMPDIR || tmpdir(), "cracktro-voice-design") },
    },
  });
  const cmd = positionals[0] || "check";
  try {
    if ((cmd === "build" || cmd === "voices") && (!o.python || !isAbsolute(o.python))) {
      throw new Error("set --python to the absolute path of a trusted Qwen3-TTS venv interpreter");
    }
    if (cmd === "check") {
      const problems = check();
      problems.forEach(p => console.log(p));
      console.log(
        problems.length
          ? `${problems.length} voice problems; see .github/skills/cracktro-voice/SKILL.md#setup-once-per-machine; run: HF_HOME="$TMPDIR/hf" node .github/skills/cracktro-voice/voice.mjs build --python "\${VOICE_VENV:?set VOICE_VENV to the existing trusted venv}/bin/python" --jobs 3`
          : "voice track in sync"
      );
      process.exitCode = problems.length ? 1 : 0;
    } else if (cmd === "build") process.exitCode = await build(o);
    else if (cmd === "voices") process.exitCode = voices(o);
    else throw new Error(`unknown command ${cmd}: use check, build or voices`);
  } catch (e) {
    console.error(e.stack || e);
    process.exit(1);
  }
}
