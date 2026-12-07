#!/usr/bin/env python3
"""Qwen3-TTS worker for voice.mjs (see ../voice.md for setup).

  python voice.py synth JOBS.json [--threads N] [--device cpu|mps|cuda]
      Clone each persona from its committed reference clip and write every job's mono float32 samples to
      <cache>/<key>.f32. voice.mjs writes JOBS.json; run `voice.mjs build`, not this command.
  python voice.py design PERSONA [--seeds 1,2,3,4] [--out DIR] [--format wav|flac] [--threads N] [--device ...]
      Render the persona's refText from its voice.json description with Qwen3-TTS VoiceDesign, one file per
      seed (<out>/<persona>-<seed>.<format>), and print each take's median pitch. voice.mjs calls this to
      audition (`voice.mjs voices --seeds`) and to regenerate voices/<persona>.flac from its designSeed.
"""
import argparse
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
FRAME_RATE = 12.5  # Qwen3-TTS-12Hz codec frames per second


def check_runtime(engine):
    from importlib.metadata import PackageNotFoundError, version

    name, _, want = engine["runtime"].partition("==")
    try:
        have = version(name)
    except PackageNotFoundError:
        have = "not installed"
    if have != want:
        raise SystemExit(f"voice.json pins {engine['runtime']} but {sys.executable} has {name} {have}; "
                         f"run: {sys.executable} -m pip install {engine['runtime']}")


def load(model_id, dtype, threads, device):
    with open(os.path.join(HERE, "voice.json")) as f:
        engine = json.load(f)["engine"]
    check_runtime(engine)
    revision = engine.get("revisions", {}).get(model_id)
    if not revision:
        raise SystemExit(f"voice.json engine.revisions has no pinned commit for {model_id}")

    import torch
    from huggingface_hub import snapshot_download
    from qwen_tts import Qwen3TTSModel

    if threads:
        torch.set_num_threads(threads)
    # qwen-tts does not forward revision= to the processor or speech tokenizer, so load from the pinned snapshot directory.
    path = snapshot_download(model_id, revision=revision)
    model = Qwen3TTSModel.from_pretrained(path, device_map=device, dtype=getattr(torch, dtype), attn_implementation="sdpa")
    return torch, model


def trimmed_seconds(audio, rate):
    import numpy as np

    voiced = np.flatnonzero(np.abs(audio) >= 0.002)
    return 0.0 if voiced.size == 0 else (voiced[-1] - voiced[0]) / rate


def synth(args):
    import numpy as np

    with open(args.jobs) as f:
        spec = json.load(f)
    engine, cache, clips = spec["engine"], spec["cache"], spec["clips"]
    if not clips:
        return 0
    torch, model = load(engine["model"], engine["dtype"], args.threads, args.device)
    prompts = {
        p["id"]: model.create_voice_clone_prompt(ref_audio=p["ref"], ref_text=p["refText"]) for p in spec["personas"]
    }
    lo, hi = engine["secondsPerWord"]
    failed = []
    for i, clip in enumerate(clips):
        words = len(clip["text"].split())
        # An autoregressive model can truncate or ramble; reseed until the take's pace is plausible.
        best, best_miss = None, float("inf")
        for attempt in range(engine["attempts"]):
            torch.manual_seed(engine["seed"] + attempt)
            wavs, rate = model.generate_voice_clone(
                text=clip["text"],
                language=engine["language"],
                voice_clone_prompt=prompts[clip["persona"]],
                max_new_tokens=int(FRAME_RATE * (hi * words + 2)),
            )
            if rate != engine["sampleRate"]:
                raise SystemExit(f"model rate {rate} != config {engine['sampleRate']}")
            audio = np.asarray(wavs[0], dtype=np.float32)
            secs = trimmed_seconds(audio, rate)
            miss = max(0.0, lo * words - secs, secs - (hi * words + 1))
            if miss < best_miss:
                best, best_miss = audio, miss
            if miss == 0:
                break
        if best_miss:
            # Leave no cache entry so the next build retries this clip; keep going so other clips are not lost.
            failed.append(clip)
        else:
            out = os.path.join(cache, f"{clip['key']}.f32")
            tmp = f"{out}.{os.getpid()}"
            # O_EXCL: never follow a pre-planted file or symlink in the shared cache.
            with os.fdopen(os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as f:
                f.write(best.astype("<f4").tobytes())
            os.replace(tmp, out)  # atomic: parallel workers share the cache
        if i % 10 == 9 or i == len(clips) - 1:
            print(f"{os.path.basename(args.jobs)}: {i + 1}/{len(clips)}", flush=True)
    for clip in failed:
        print(f"error: no plausible take for {clip['key']} ({clip['text']!r}) in {engine['attempts']} attempts", file=sys.stderr)
    return 1 if failed else 0


def design(args):
    import librosa
    import numpy as np
    import soundfile as sf

    with open(os.path.join(HERE, "voice.json")) as f:
        config = json.load(f)
    engine = config["engine"]
    persona = next((p for p in config["personas"] if p["id"] == args.persona), None)
    if not persona:
        raise SystemExit(f"unknown persona {args.persona}")
    torch, model = load(engine["designModel"], engine["dtype"], args.threads, args.device)
    os.makedirs(args.out, exist_ok=True)
    for seed in (int(s) for s in args.seeds.split(",")):
        torch.manual_seed(seed)
        wavs, rate = model.generate_voice_design(text=persona["refText"], language=engine["language"], instruct=persona["description"])
        out = os.path.join(args.out, f"{persona['id']}-{seed}.{args.format}")
        sf.write(out, wavs[0], rate, subtype="PCM_16")
        f0, _, _ = librosa.pyin(librosa.resample(np.asarray(wavs[0], dtype=np.float32), orig_sr=rate, target_sr=16000), fmin=60, fmax=400, sr=16000)
        print(f"{out}\tmedian F0 {np.nanmedian(f0):.0f} Hz", flush=True)
    return 0


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("synth")
    s.add_argument("jobs")
    d = sub.add_parser("design")
    d.add_argument("persona")
    d.add_argument("--seeds", default="1,2,3,4")
    d.add_argument("--out", default=os.path.join(os.environ.get("TMPDIR", "/tmp"), "cracktro-voice-design"))
    d.add_argument("--format", choices=("wav", "flac"), default="wav")
    for p in (s, d):
        p.add_argument("--threads", type=int, default=0)
        p.add_argument("--device", default="cpu")
    args = ap.parse_args()
    return synth(args) if args.cmd == "synth" else design(args)


if __name__ == "__main__":
    sys.exit(main())
