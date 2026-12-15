---
name: cracktro-refresh-workflow-editor
description: Recapture the gh aw compile output shown on the cracktro "13 lines you write. 2,428 you don't." slide and update deck/workflow-editor.js.
---

# Refresh: 13 lines you write. 2,428 you don't.

Stage: plan (review.stage: plan). The slide is illustrative: one synthetic workflow, compiled once. Only the captured frames (steps 1 and 2, also the Clean and Typo presets) carry numbers; Compile runs live in the viewer's browser at any step and is never recorded.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| Synthetic `.github/workflows/triage.md` (the `SAMPLE` string in the slide block) | scratch repository | The file in the editor | `gh aw compile` result: lock lines, size, job names; the error for `engine: copliot` |
| `cmd/gh-aw-wasm/main.go`, `docs/public/wasm/compiler-loader.js`, `docs/public/wasm/compiler-worker.js` at `01646525311b1b7814bf46ce2fd3ca01064e8b2c` | `$REPO` | The browser build behind Compile | API only (`createWorkerCompiler`, `compile`); no data |

## 1. Slide

- Heading: **13 lines you write. 2,428 you don't.** (`id: "workflow-editor"`, `group: "data"`, main line of the AW factory band, after `chaos-pr-bundle-fuzzer`, before `choose-your-own-workflow`).
- Marker: `grep -n "// 13 lines you write. 2,428 you don't." docs/public/cracktro/deck/workflow-editor.js`, then use `view_range`.
- CSS prefix: `wfe-`; heading in the shared `slide-head`, caption in `dhm-cap`.
- Data lives in the slide block:
  - `SAMPLE`: the 13-line workflow. `TYPO` replaces `engine: copilot` with `engine: copliot` (line 2).
  - `LOCK`: lock file lines (`2428`), also the shared scale of the length bars.
  - `JOBS`: job names of the lock file in pipeline order (`pre_activation, activation, agent, detection, safe_outputs, conclusion`).
  - `OK`: the two CLI success lines (`✓ .github/workflows/triage.md (170.6 KB)`, `✓ Compiled 1 workflow: 1 succeeded, 0 warnings`).
  - `ERR`: the CLI error for the typo, without the code frame and the docs link.
  - In `show(1)`: `"2,428"` lines and `"170.6 KB · 6 jobs"`. In `show(2)`: `"line 2"` (the error is at `triage.md:2:1`).
  - Caption (`wfe-cap`) and `notes:` name the commit the capture was made at (short SHA).
- The heading (`letters("2,428 you don't.")`, the `// 13 lines …` marker comments, the `slides.md` heading and `docs/tests/talk.spec.ts`) repeats `LOCK`; change them together.
- Keep `slides.md` Summary and Captions in step with these numbers.

## 2. Window & snapshot

- One compile, no time window. Snapshot = the gh-aw commit the CLI was built from (currently `0164652`).
- Recapture when the compiler changes the lock file materially (size moves more than about 5 %, the job set changes) or the engine list in the error changes.

## 3. Sources

- `gh aw compile` built from the snapshot commit (`make build`), run in a scratch Git repository so no repository `aw.json` applies.

## 4. Queries

```bash
make build && cp gh-aw "$TMPDIR/gh-aw"
d=$(mktemp -d "$TMPDIR/wfe.XXXXXX") && cd "$d" && git init -q && mkdir -p .github/workflows
node -e 'process.stdout.write(process.argv[1])' "$SAMPLE" > .github/workflows/triage.md   # SAMPLE copied from the slide block
"$TMPDIR/gh-aw" compile triage                                      # OK lines and KB
wc -l .github/workflows/triage.lock.yml                             # lines
awk '/^jobs:/{j=1;next} j&&/^  [a-z_]+:$/{gsub(/[ :]/,"");print}' .github/workflows/triage.lock.yml   # JOBS
sed -i.bak 's/engine: copilot/engine: copliot/' .github/workflows/triage.md && "$TMPDIR/gh-aw" compile triage   # ERR
```

## 5. Live compile checks

- `make build-wasm && ./scripts/bundle-wasm-docs.sh` produces `docs/public/wasm/gh-aw.wasm` and `wasm_exec.js` (gitignored).
- The slide must not request any `/wasm/` resource until the editor is focused, edited or Compile is pressed; stepping and the Clean/Typo presets never load it (`docs/tests/talk.spec.ts`, "workflow-editor loads the WASM compiler only on intent").
- The browser build skips network validation and warns about it; its line count can differ slightly from the CLI's. Never copy live numbers into the captured frames.
