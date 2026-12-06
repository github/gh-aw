# Cracktro voice track

Part of the cracktro skill (`SKILL.md`). Scripts, `voice.json`, `personas.md` and the persona reference clips live in `tts/`.

Paths are gh-aw's deck layout; in another repository read `.github/cracktro.md` (first run: `setup.md`) and substitute its `deck` and `slides`.

The kiosk voice (V) plays `docs/public/cracktro/voice/<slide id>.webm`. Each file is a two-anchor
read of that slide's `slides.md` Captions. `voice/index.js` (`window.CracktroVoice`) maps each slide id to
`[caption hash, duration s]`. The runtime plays a file only when its hash matches the slide's current captions.
Any other slide falls back to browser `speechSynthesis`, so a stale file never speaks the wrong words.

- Engine, voices, timing, encoding and pronunciations (`lexicon`) are in `tts/voice.json`. Each persona's voice is generated from its text `description` into a reference clip, `tts/voices/<persona>.flac`, which every slide clones. `tts/voices/index.json` records which design inputs produced each clip. Editing `tts/voice.json` changes the config fingerprint and rebuilds every slide.
- Anchor identities and caption-writing rules are in `tts/personas.md`. Read it before writing captions.
- Encoding choices and model licences are in `../speech-audio-encoding/SKILL.md`.

## When slides or captions change (mandatory)

Adding a slide, or changing a slide's Captions, needs a new clip in the same change. Removing or renaming a slide leaves an orphan clip, which `check` reports. Run these from the repository root, then commit `voice/index.js` together with the changed `.webm` files:

```bash
node .github/skills/cracktro/tts/voice.mjs check           # dependency-free; exit 1 lists stale/missing/orphan slides
HF_HOME="$TMPDIR/hf" node .github/skills/cracktro/tts/voice.mjs build --python "${VOICE_VENV:?set VOICE_VENV to the existing trusted venv}/bin/python" --jobs 3
node .github/skills/cracktro/tts/voice.mjs check           # must print "voice track in sync"
```

`docs/tests/talk.spec.ts` ("keeps the recorded voice track in sync…") fails when the track is stale or has orphan
files, or when it exceeds the size budget. If you can't run the build, say so in the PR. The deck still speaks the
changed slides through the fallback.

## Setup (once per machine)

```bash
: "${TMPDIR:?Set TMPDIR to a writable temporary directory}"
VOICE_VENV="$(mktemp -d "$TMPDIR/qwen-tts-venv.XXXXXX")" || { echo "Failed to create the private voice venv directory." >&2; exit 1; }
export VOICE_VENV
python3.12 -m venv "$VOICE_VENV" || exit 1  # or: uv venv -p 3.12 "$VOICE_VENV"
"$VOICE_VENV/bin/pip" install qwen-tts==0.1.1 soundfile || exit 1
npm install --prefix "$TMPDIR/voicegen" ffmpeg-static@5.3.0 || exit 1
printf 'export VOICE_VENV=%q\n' "$VOICE_VENV"
```

The first build downloads Qwen3-TTS 1.7B Base (Apache-2.0, about 4.2 GB) into the Hugging Face cache. VoiceDesign, another 4.2 GB, downloads only the first time a voice is redesigned. Set
`HF_HOME="$TMPDIR/hf"` to keep it in scratch. Save the printed `export VOICE_VENV=...` line for later shells, and use it only while that trusted venv still exists.

`tts/voice.py` refuses to run unless the installed `qwen-tts` matches `engine.runtime`, and loads each model from the commit in
`engine.revisions`. To adopt new weights, set the new commit sha there, then rerun `voices` (for VoiceDesign) and `build`:
both are part of the fingerprint, so `check` reports the affected clips stale.

## Build options

- `build` rebuilds only stale slides. Add `--slides a,b` to limit it to specific ids, or `--force` to rebuild everything.
- `--jobs N` sets the number of `voice.py` workers (each loads the model, about 8 GB RAM); `--threads N` sets torch threads per worker.
  On CPU, an 18-core Apple M-series laptop takes about 45 min with 3 jobs for a full rebuild; a single slide takes under a minute.
- `--device mps` (Apple GPU) or `--device cuda` is much faster where the GPU is reachable; the command sandbox blocks Metal, so the default is `cpu`.
- `--python PATH` is required for `build` and `voices`: pass the absolute path of a trusted venv interpreter. There is no default or PATH lookup. Setup creates a private venv; keep `VOICE_VENV` in the same shell or set it to an existing trusted venv. `check` needs no interpreter.
- `--deps DIR` (default `$TMPDIR/voicegen`) holds ffmpeg-static, or pass `--ffmpeg PATH`.
- `--cache DIR` (default `$TMPDIR/cracktro-voice-cache`) caches one clip per caption turn by engine, persona, reference clip and text.
  Changing only timing or encoding still changes the fingerprint, but re-encodes from the cache without resynthesizing.
  A clip whose takes all miss the `engine.secondsPerWord` pace is not cached and fails the build; rerun to retry only those clips, or raise `engine.attempts` or reword the caption.

## Changing a voice

A voice is defined by its persona's `description` in `tts/voice.json`, together with `refText` (the sentence the reference clip speaks) and `designSeed`. Never edit `tts/voices/*.flac` by hand. To change a voice:

1. Edit the persona's `description` and update `tts/personas.md` to match.
2. Optionally audition seeds. This renders one candidate per seed to `$TMPDIR/cracktro-voice-design/<persona>-<seed>.wav` and prints each take's median pitch. It leaves `tts/voices/` untouched:

   ```bash
   HF_HOME="$TMPDIR/hf" node .github/skills/cracktro/tts/voice.mjs voices --python "${VOICE_VENV:?set VOICE_VENV to the existing trusted venv}/bin/python" --personas host --seeds 1,2,3,4
   ```

   Play the candidates in the browser canvas, let the author pick one, and set it as `designSeed`.
3. Run `build`. It regenerates every reference clip whose inputs changed, updates `tts/voices/index.json`, then rebuilds all slides. To regenerate only the clips and listen before a full build, run `voices` without `--seeds`. Add `--force --personas a,b` to regenerate clips even when their inputs are unchanged.
4. Commit `tts/voice.json`, `tts/personas.md`, `tts/voices/` and the rebuilt track together.

`check` reports a reference clip as stale when its inputs changed or when the file no longer matches `tts/voices/index.json`. Generation is deterministic: the same inputs reproduce a clip to within ±1 LSB. Clips are kept untrimmed, because trimming the tail makes clones stumble. Keep the 32 kbps `application audio` encode: `voip` and lower bitrates sound robotic. Never clone a recording of a real person.

## Runtime wiring

- `docs/public/cracktro/index.html` loads `./voice/index.js` before `deck.js`.
- `deck.js` passes `voice: window.CracktroVoice` to `CracktroDeck.create`. Its type (`base`, `slides`) is in `runtime.d.ts`.
- In `runtime.js`, `voiceClip(i)` returns the clip URL when `captionHash` matches (or captions are absent), and `voicePlay` plays it. On an error or a rejected `play()`, it falls back to `voiceSpeak`.
- The hash is `captionHash` in `build/slides.js`. Keep the runtime copy (`engine/runtime.js`) identical.
- `captions.js` is generated by the docs build and dev server. Under the bare `python3 -m http.server` preview (or `file://`) it is missing, so the recorded clips play unverified (the hash cannot be checked) and captions show only headings. Use `npm run dev` in `docs/` to check sync.
- `voicePlay` retries a `play()` rejected with `AbortError` (an interrupted load) once before falling back to speech synthesis, which sounds robotic.
- To check sync in a running deck, call `CracktroDeck.deck().voiceSync()` (browser canvas or console). It reports `synced`, `stale`, `missing` and `unverified` slide ids plus `orphans` (table ids with no slide), and `ok` only when all are synced. Without `captions.js`, every clip is `unverified`. `CracktroDeck.deck().list()` gives each slide's `voice` status. Playwright asserts both in `docs/tests/talk.spec.ts`.

## Rules

- Files live only in `docs/public/cracktro/voice/`; never under `assets/` (avatars only).
- Never add URLs to `runtime.js` or `deck.js`; clips load relative to the deck.
- Never commit audition samples. Commit only the generated `tts/voices/<persona>.flac` reference clips and `tts/voices/index.json`.
