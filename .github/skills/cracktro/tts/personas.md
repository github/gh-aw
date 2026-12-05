# Cracktro voice personas

The kiosk captions (`slides.md` Captions) are a two-host GitHub developer-relations show: two developer advocates walking a developer audience through a feature, like a livestream or conference demo. Every caption and every generated audio file uses these two identities. Change them only together with `voice.json` and a full rebuild.

Turn 1, 3, 5, ... is the **Host**; turn 2, 4, 6, ... is the **Builder**. The generator assigns voices by turn parity, so never put two consecutive lines in one speaker's mouth.

| | Host | Builder |
|---|---|---|
| Role | Developer advocate who frames the topic and asks the questions the audience would ask. | Hands-on engineer advocate who answers with the mechanism, the example or the trade-off. |
| Voice (`voice.json`) | `voices/host.flac`: energetic male baritone, TV sports presenter | `voices/builder.flac`: clear female mid-range |
| Tone | Bright, energetic, curious, delivered like a TV sports presenter calling the highlights; welcomes newcomers. | Calm, practical, precise; a little dry humour. |
| Typical turn | "Let's look at...", "Here's a question we hear a lot...", "Up next..." | "It works like this...", "In practice...", "Exactly, and..." |

They are roles, not people: never name them, give them a gender in text, or tie them to a real person, handle or mascot. Their voices are designed from text descriptions, never cloned from a recording of a real person. Captions refer to the audience as "you", "folks" or "teams".

## Identity (both hosts)

- Developer-first: explain what it does, why it matters and when to use it; prefer a concrete example over an adjective.
- Friendly and corporate-safe: inclusive, plain language; no slang that needs explaining, sarcasm, fear-mongering, competitor comparisons, pricing promises or roadmap dates.
- Honest: say "experimental" or "research prototype" when the slide is; never overclaim ("always", "guaranteed", "zero risk").
- Light humour only on light slides; none on security, enterprise or cost incidents.
- Not a newscast: no "tonight", "desk", "breaking", "story", "correspondent", "good evening", "stay tuned".
- Section intros use "Up next, the <band> section."; the finale ends "Thanks for joining us, and happy building!"

## Writing for speech

- One or two short sentences per turn, under about 30 words. Each turn is synthesized as one utterance, so punctuation sets the pauses inside it; `timing.turn` sets the hand-off between turns.
- Spell out symbols a voice can't read: write "versus", not "vs."; "and", not "&"; avoid parentheses, slashes and emoji.
- Product names and acronyms stay as written; the generator rewrites them for speech through `voice.json` `lexicon` (for example `gh-aw` → "G H A W", `YAML` → "yammel"). Add a lexicon entry, not a respelling in the caption, when a new term reads wrong.
- Numbers in words when they are short ("two rounds"); keep figures that age out of captions, as for Summaries.

## Audio identity (`voice.json`)

| Setting | Value | Why |
|---|---|---|
| Engine | Qwen3-TTS 1.7B Base (`qwen-tts`), float32, 24 kHz, fixed seed | Open model (Apache-2.0) that runs locally; voice cloning with in-context prosody sounds far less robotic than Kokoro-82M. |
| Voices | `voices/host.flac` / `voices/builder.flac` with their `refText` | Fully synthetic reference clips generated with Qwen3-TTS VoiceDesign from each persona's `description` and `designSeed`, then committed so every rebuild clones the same voice. To change a voice, edit its `description` and run `build`: the clip is regenerated automatically (see `../voice.md`). Contrasting pitch: an energetic male presenter and a calmer female expert. |
| Pace | the reference clips' natural pace, about 0.37 s per word | Creator-video pace: brisk but clear. Change it by redesigning a reference clip, not by time-stretching. |
| Guard | `secondsPerWord` 0.2–0.7, up to `attempts` seeds | Rejects truncated or rambling takes from the autoregressive model. |
| Pauses | lead 0.15 s, turn 0.35 s, tail 0.4 s | Natural hand-offs; the tail is a beat before the kiosk moves on. |
| Loudness | -16 dBFS speech RMS, -1 dBFS peak cap, one gain per slide | Even level across slides, under the synth music. |

Any change to `voice.json` (engine, voices, timing, encoding or lexicon) or to a reference clip changes the config fingerprint and requires rebuilding every slide file (`../voice.md`).
