#!/usr/bin/env node
// Generated voice track for the cracktro kiosk voice (V): one WebM/Opus file per slide, docs/public/cracktro/voice/<id>.webm,
// plus the lookup table voice/index.js (window.CracktroVoice) mapping each slide id to [caption hash, duration s].
// The runtime plays a slide's file only when its hash matches the slide's current captions, else falls back to
// browser speech synthesis, so a stale track never speaks the wrong words. A caption edit regenerates one file.
//
// Run from the repository root:
//   node .github/skills/cracktro-voice/voice.mjs check              # dependency-free sync report; exit 1 when stale
//   node .github/skills/cracktro-voice/voice.mjs build [--force] [--slides a,b] [--jobs N] [--threads N] [--device D] [--python PATH] [--deps DIR] [--cache DIR] [--ffmpeg PATH]
// build runs the Qwen3-TTS worker voice.py in a Python venv and needs ffmpeg-static (see SKILL.md for setup);
// synthesized caption turns are cached in --cache.
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { availableParallelism, tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

const ROOT = resolve(fileURLToPath(new URL("../../..", import.meta.url)));
const PUBLIC = join(ROOT, "docs/public");
const VOICE_DIR = join(PUBLIC, "cracktro/voice");
const TABLE = join(VOICE_DIR, "index.js");
const CONFIG_FILE = fileURLToPath(new URL("./voice.json", import.meta.url));
const { loadSlides, captionHash } = await import(pathToFileURL(join(ROOT, "docs/src/lib/cracktro/slides.js")).href);

const CONFIG_TEXT = readFileSync(CONFIG_FILE, "utf8");
const CONFIG = JSON.parse(CONFIG_TEXT);
// Persona reference clips define the cloned voices, so their bytes are part of every clip's identity.
const REFS = Object.fromEntries(
  CONFIG.personas.map(p => {
    const file = join(dirname(CONFIG_FILE), p.ref);
    return [p.id, { file, sha: existsSync(file) ? createHash("sha256").update(readFileSync(file)).digest("hex") : "missing" }];
  })
);
// Any change to voices, reference clips, timing, encoding or lexicon invalidates every slide file.
const FINGERPRINT = createHash("sha256")
  .update(JSON.stringify([CONFIG, Object.values(REFS).map(r => r.sha)]))
  .digest("hex")
  .slice(0, 12);

export const voiceFile = id => join(VOICE_DIR, `${id}.webm`);

export function readTable(file = TABLE) {
  if (!existsSync(file)) return { version: CONFIG.version, config: "", slides: {} };
  const scope = {};
  new Function("window", readFileSync(file, "utf8"))(scope);
  return scope.CracktroVoice;
}

// Sync report: slides missing or stale in the table, entries for removed slides, missing or orphan files.
export function check(slides = loadSlides(), table = readTable()) {
  const problems = [];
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
const clipKey = (text, p) => createHash("sha256").update(JSON.stringify([CONFIG.engine, p, REFS[p.id].sha, text])).digest("hex");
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
  const runs = Array.from({ length: jobs }, (_, k) => {
    const spec = join(cache, `jobs-${process.pid}-${k}.json`);
    const mine = todo.filter((_, i) => i % jobs === k).map(([text, p]) => ({ key: clipKey(text, p), text, persona: p.id }));
    writeFileSync(spec, JSON.stringify({ engine: CONFIG.engine, cache, personas, clips: mine }));
    return new Promise((ok, fail) => {
      const child = spawn(o.python, [fileURLToPath(new URL("./voice.py", import.meta.url)), "synth", spec, `--threads=${threads}`, `--device=${o.device}`], { stdio: ["ignore", "inherit", "pipe"] });
      let err = "";
      child.stderr.on("data", d => {
        err = (err + d).slice(-4000);
        for (const line of String(d).split("\n")) if (line.startsWith("warning:")) console.warn(line);
      });
      child.on("exit", code => (rmSync(spec, { force: true }), code ? fail(new Error(`voice.py worker ${k} exited ${code}:\n${err}`)) : ok()));
      child.on("error", e => fail(new Error(`cannot run ${o.python} (set --python to the Qwen3-TTS venv python): ${e.message}`)));
    });
  });
  await Promise.all(runs);
  const left = todo.filter(([t, p]) => !existsSync(clipFile(o, t, p))).length;
  if (left) throw new Error(`${left} clips still missing after synthesis; rerun build (cached clips are kept)`);
  console.log(`synthesized in ${((Date.now() - t0) / 1000).toFixed(0)}s`);
}

const readClip = (o, text, p) => new Float32Array(new Uint8Array(readFileSync(clipFile(o, text, p))).buffer);

async function build(o) {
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
      for (const p of parts) all.set(p, off), (off += p.length);
      // one gain per slide: target RMS (dBFS) over speech, never past -1 dBFS peak, so every slide plays equally loud
      for (const x of all) if (Math.abs(x) > 0.01) (sum += x * x), n++, (peak = Math.max(peak, Math.abs(x)));
      const gain = Math.min(10 ** (encode.loudness / 20) / Math.sqrt(sum / Math.max(1, n)), 10 ** (-1 / 20) / Math.max(peak, 1e-6));
      for (let i = 0; i < all.length; i++) all[i] *= gain;
      const tmp = join(resolve(o.cache), `${s.id}.${process.pid}.wav`);
      writeFileSync(tmp, wav(all, rate));
      const out = voiceFile(s.id);
      execFileSync(ffmpeg, ["-hide_banner", "-loglevel", "error", "-y", "-i", tmp, "-ac", "1", "-c:a", encode.codec, "-b:a", encode.bitrate, "-vbr", "on", "-application", encode.application, "-compression_level", "10", "-map_metadata", "-1", "-fflags", "+bitexact", "-flags:a", "+bitexact", "-f", "webm", out]);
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
      python: { type: "string", default: join(process.env.TMPDIR || tmpdir(), "qwen-tts-venv/bin/python") },
      device: { type: "string", default: "cpu" },
      cache: { type: "string", default: join(process.env.TMPDIR || tmpdir(), "cracktro-voice-cache") },
      ffmpeg: { type: "string" },
      jobs: { type: "string", default: String(Math.max(1, Math.min(3, Math.floor(availableParallelism() / 6)))) },
      threads: { type: "string" },
      slides: { type: "string" },
    },
  });
  const cmd = positionals[0] || "check";
  try {
  if (cmd === "check") {
    const problems = check();
    problems.forEach(p => console.log(p));
    console.log(problems.length ? `${problems.length} voice problems; run: node .github/skills/cracktro-voice/voice.mjs build` : "voice track in sync");
    process.exitCode = problems.length ? 1 : 0;
  } else if (cmd === "build") process.exitCode = await build(o);
  else throw new Error(`unknown command ${cmd}: use check or build`);
  } catch (e) {
    console.error(e.stack || e);
    process.exit(1);
  }
}
