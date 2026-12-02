// Cracktro voice-track fingerprint: .github/skills/cracktro-voice/voice.mjs stamps it into docs/public/cracktro/voice/index.js
// and the Playwright tests check the committed track against it, so both share this one implementation.

import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { dirname, extname, isAbsolute, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const VOICE_CONFIG_FILE = new URL("../../../../.github/skills/cracktro-voice/voice.json", import.meta.url);

const sha256 = buf => createHash("sha256").update(buf).digest("hex");

/**
 * Resolves a persona `ref` to a .flac file inside `<dir>/voices/`, rejecting absolute or traversing paths, since
 * voice.mjs overwrites this file when it regenerates a voice and hashes it into the published fingerprint.
 * @param {string} dir directory containing voice.json
 * @param {string} ref persona `ref` from voice.json
 */
export function personaRefFile(dir, ref) {
  const base = resolve(dir, "voices") + sep;
  const file = resolve(dir, ref);
  if (isAbsolute(ref) || !file.startsWith(base) || extname(file) !== ".flac") {
    throw new Error(`voice.json persona ref ${JSON.stringify(ref)} must be a .flac file under voices/`);
  }
  return file;
}

/**
 * Hashes each persona reference clip (sha "missing" when absent) and the 12-character fingerprint of the parsed
 * voice.json plus those clip hashes: any change to voices, reference clips, timing, encoding or lexicon changes it.
 * @param {{ personas: { id: string, ref: string }[] }} config parsed voice.json
 * @param {string} dir directory containing voice.json; persona `ref` paths are relative to it
 * @returns {{ refs: Record<string, { file: string, sha: string }>, fingerprint: string }}
 */
export function voiceFingerprint(config, dir) {
  const refs = config.personas.map(p => {
    const file = personaRefFile(dir, p.ref);
    return [p.id, { file, sha: existsSync(file) ? sha256(readFileSync(file)) : "missing" }];
  });
  const fingerprint = sha256(JSON.stringify([config, refs.map(([, r]) => r.sha)])).slice(0, 12);
  return { refs: Object.fromEntries(refs), fingerprint };
}

/**
 * Reads voice.json and returns its parsed config with {@link voiceFingerprint}.
 * @param {string | URL} [file]
 */
export function readVoiceFingerprint(file = VOICE_CONFIG_FILE) {
  const path = file instanceof URL ? fileURLToPath(file) : file;
  const config = JSON.parse(readFileSync(path, "utf8"));
  return { config, ...voiceFingerprint(config, dirname(path)) };
}
