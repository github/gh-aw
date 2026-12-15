---
name: cracktro-refresh-try-the-compiler
description: Recapture the gh aw compile output shown on the cracktro "The compiler runs in your browser." slide and update deck.js.
---

# Refresh: The compiler runs in your browser.

Stage: plan (review.stage: plan). The slide is illustrative: one synthetic workflow, compiled once. Only the captured frames (steps 1 and 2) carry numbers; step 3 compiles live in the viewer's browser and is never recorded.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| Synthetic `.github/workflows/triage.md` (the `SAMPLE` string in the slide block) | scratch repository | The file in the editor | `gh aw compile` result: lock lines, size, job names; the error for `engine: copliot` |
| `cmd/gh-aw-wasm/main.go`, `docs/public/wasm/compiler-loader.js`, `docs/public/wasm/compiler-worker.js` at `01646525311b1b7814bf46ce2fd3ca01064e8b2c` | `$REPO` | The browser build used by the live step | API only (`createWorkerCompiler`, `compile`); no data |

## 1. Slide

- Heading: **The compiler runs in your browser.** (`group: "platform"`, `under: "intent"`, Agentic Workflows band, after `authoring-loop`).
- Marker: `grep -n "// The compiler runs in your browser." docs/public/cracktro/deck.js`, then use `view_range`. Never read deck.js whole.
- CSS prefix: `tbc-`; reuses the guide board (`gd-*`).
- Data lives in the slide block:
  - `SAMPLE`: the 13-line workflow. `TYPO` replaces `engine: copilot` with `engine: copliot` (line 2).
  - `JOBS`: job names of the lock file in pipeline order (`pre_activation, activation, agent, detection, safe_outputs, conclusion`).
  - `OK`: the two CLI success lines (`✓ .github/workflows/triage.md (170.6 KB)`, `✓ Compiled 1 workflow: 1 succeeded, 0 warnings`).
  - `ERR`: the CLI error for the typo, without the code frame and the docs link.
  - In `show(1)`: `"2,428"` lines and `"170.6 KB · 6 jobs"`. In `show(2)`: `"2:1"`.
  - Caption (`gd-cap`) and `notes:` name the commit the capture was made at (short SHA).
- Keep `slides.md` Summary and Captions in step with these numbers.

## 2. Window & snapshot

- One compile, no time window. Snapshot = the gh-aw commit the CLI was built from (currently `0164652`).
- Recapture when the compiler changes the lock file materially (size moves more than about 5 %, the job set changes) or the engine list in the error changes.

## 3. Sources

- `gh aw compile` built from the snapshot commit (`make build`), run in a scratch Git repository so no repository `aw.json` applies.

## 4. Queries

```bash
make build && cp gh-aw "$TMPDIR/gh-aw"
d=$(mktemp -d "$TMPDIR/tbc.XXXXXX") && cd "$d" && git init -q && mkdir -p .github/workflows
node -e 'process.stdout.write(process.argv[1])' "$SAMPLE" > .github/workflows/triage.md   # SAMPLE copied from the slide block
"$TMPDIR/gh-aw" compile triage                                      # OK lines and KB
wc -l .github/workflows/triage.lock.yml                             # lines
awk '/^jobs:/{j=1;next} j&&/^  [a-z_]+:$/{gsub(/[ :]/,"");print}' .github/workflows/triage.lock.yml   # JOBS
sed -i.bak 's/engine: copilot/engine: copliot/' .github/workflows/triage.md && "$TMPDIR/gh-aw" compile triage   # ERR
```

## 5. Live step checks

- `make build-wasm && ./scripts/bundle-wasm-docs.sh` produces `docs/public/wasm/gh-aw.wasm` and `wasm_exec.js` (gitignored).
- The slide must not request any `/wasm/` resource until the editor is focused, edited or Compile is pressed (`docs/tests/talk.spec.ts`, "try-the-compiler loads the WASM compiler only on intent").
- The browser build skips network validation and warns about it; its line count can differ slightly from the CLI's. Never copy live numbers into the captured frames.
