---
name: speech-audio-encoding
description: Generate speech with an open local TTS model and encode it with ffmpeg as small, deterministic, web-playable Opus files.
---

# Speech audio encoding

Use this skill to turn text into speech audio that ships in a repository or a static site. It is based on the githubnext/agentics `workflows/shared/ffmpeg.md` guidance (Opus for voice, strip metadata, hash inputs for caching). For the cracktro deck, the `cracktro` skill's voice guide (`../cracktro/voice.md`) wraps all of this in one script.

## Rules

- Generate with a local open model: Qwen3-TTS 1.7B (`qwen-tts`, Apache-2.0, 24 kHz mono). No cloud TTS, keys or uploads. Write the model ids, pinned Hugging Face commit shas, dtype, seed and persona descriptions into a committed config, load each model from `snapshot_download(id, revision=sha)` (qwen-tts does not forward `revision=` to every component), check the installed `qwen-tts` version before loading, and commit each voice's reference clip, so a rerun reproduces the voice.
- Install tools in `$TMPDIR`, never in the repository: a Python 3.12 venv with `pip install qwen-tts==0.1.1 soundfile`, and `npm install --prefix "$TMPDIR/<name>-deps" ffmpeg-static@5.3.0`. `ffmpeg-static` ships libopus; a system `ffmpeg` with `--enable-libopus` works too (`ffmpeg -hide_banner -encoders | grep opus`).
- Set `HF_HOME="$TMPDIR/hf"` so the model download (about 4.2 GB per 1.7B checkpoint) lands in scratch. The first run needs network; later runs are offline.
- Commit only the encoded files, a generated lookup table and the small reference clips (FLAC), never WAV, caches, venvs or `node_modules`.
- Label the output as synthetic speech in the generated table's header.

## Licenses (checked for qwen-tts 0.1.1)

| Component | License | Shipped? |
|---|---|---|
| Qwen3-TTS weights (`Qwen/Qwen3-TTS-12Hz-1.7B-Base`, `-1.7B-VoiceDesign`, `Qwen3-TTS-Tokenizer-12Hz`) | Apache-2.0; commercial use allowed | No, only the generated audio |
| `qwen-tts` (inference code), `transformers`, `accelerate` | Apache-2.0 | No |
| `torch` | BSD-3-Clause style (bundled parts Apache-2.0, MIT, ISC and similar permissive licenses) | No |
| `librosa`, `soundfile` | ISC, BSD-3-Clause | No |
| `ffmpeg-static` (FFmpeg binary) | GPL-3.0-or-later | No: a build tool only; GPL does not cover its output files |

Only the encoded audio and the synthetic reference clips are committed. Credit the model in the generated file header (for example "Synthetic speech: Qwen3-TTS (Apache-2.0)"). Re-check these licenses when you bump a version or switch models. Many popular open TTS models are non-commercial (F5-TTS, XTTS, Fish Speech, Higgs Audio, OmniVoice); do not use them. Never clone a recording of a real person: design each voice from a text description (VoiceDesign) and clone only that synthetic clip.

Smaller permissive alternatives: Qwen3-TTS 0.6B Base (Apache-2.0, about 1.4x faster on CPU, slightly lower naturalness scores) and Kokoro-82M (`kokoro-js`, Apache-2.0, real-time on CPU but noticeably more robotic).

## Generate

```python
import torch
from qwen_tts import Qwen3TTSModel

design = Qwen3TTSModel.from_pretrained("Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign", device_map="cpu", dtype=torch.float32)
torch.manual_seed(2)
wavs, sr = design.generate_voice_design(text=ref_text, language="English", instruct="Male, early thirties, low baritone pitch, ...")
# save wavs[0] once as the persona's reference clip (FLAC, untrimmed), then for every line:
tts = Qwen3TTSModel.from_pretrained("Qwen/Qwen3-TTS-12Hz-1.7B-Base", device_map="cpu", dtype=torch.float32)
prompt = tts.create_voice_clone_prompt(ref_audio="voices/host.flac", ref_text=ref_text)
torch.manual_seed(1)
wavs, sr = tts.generate_voice_clone(text="Hello, and welcome!", language="English", voice_clone_prompt=prompt)  # 24000 Hz
```

- Use float32 on CPU (bfloat16 on CPU is over 10x slower); `device_map="mps"` or `"cuda"` is much faster where a GPU is reachable.
- Synthesize one short caption turn (up to about 30 words) at a time: the model phrases it as one utterance, with natural pauses at punctuation.
- Seed every clip and bound `max_new_tokens` (12.5 codec frames per second); reject takes whose seconds per word are implausible and retry with the next seed, since an autoregressive model can truncate or ramble.
- Trim the clip's leading and trailing near-silence, then insert your own pauses (silence buffers) between turns so timing is controlled and identical everywhere.
- Rewrite acronyms and product names for speech with a lexicon (`gh-aw` → "G H A W") before synthesis; keep the displayed text unchanged.
- Cache each clip by `sha256(engine config, persona, reference clip bytes, text)` in `$TMPDIR`; regenerate only what changed.
- Normalize once per output file (one gain for the whole file), targeting about -16 dBFS RMS over speech with a -1 dBFS peak cap, so clips inside a file keep their relative level.

## Encode

Concatenate in memory, write one 16-bit PCM WAV, then:

```bash
ffmpeg -hide_banner -loglevel error -y -i in.wav \
  -ac 1 -c:a libopus -b:a 32k -vbr on -application audio -compression_level 10 \
  -map_metadata -1 -fflags +bitexact -flags:a +bitexact -f webm out.webm
```

| Choice | Value | Why |
|---|---|---|
| Codec | Opus (`libopus`) | Best quality per bit for speech; decoded natively by Chrome, Edge, Firefox and Safari 15+. |
| Container | WebM (`.webm`, `audio/webm; codecs=opus`) | Broadest browser support for Opus, including Safari; Ogg works everywhere except older Safari. |
| Channels | mono (`-ac 1`) | Speech has no stereo image; halves the size. |
| Bitrate | 32 kbps VBR | Near-transparent for 24 kHz synthetic speech; 20k and below add a metallic, robotic edge to TTS, and 12k (agentics default) is audibly band-limited. About 240 KB per minute. |
| Application | `audio` | Full-band, natural timbre; `voip` favours intelligibility over naturalness and makes synthetic voices sound more robotic. |
| Determinism | `-map_metadata -1 -fflags +bitexact -flags:a +bitexact` | No encoder tags or timestamps, so identical input gives identical bytes and clean diffs. |

For a fallback where Opus is unavailable, AAC: `-c:a aac -b:a 32k -ac 1 -movflags +faststart out.m4a` (about twice the size). Feature-detect with `audio.canPlayType("audio/webm; codecs=opus")` and fall back to browser `speechSynthesis` rather than shipping both, unless the target audience needs it.

## Verify

- Duration: decode and compare to the PCM length (`ffmpeg -i out.webm -f null -` prints the final `time=`; `ffprobe -v error -show_entries format=duration -of csv=p=0 out.webm` if ffprobe exists). They must agree within 0.1 s, otherwise segment offsets in the lookup table are wrong.
- Listen to at least one file start, middle and end (`afplay`, or the browser).
- Record each file's duration and every segment's `[start, end]` in seconds (3 decimals) in the lookup table; seek with `audio.currentTime = start` and stop at `end`.
- Size: report KiB per file; investigate anything over about 200 KB per minute.
