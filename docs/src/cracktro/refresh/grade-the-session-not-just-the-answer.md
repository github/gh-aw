---
name: cracktro-refresh-grade-the-session-not-just-the-answer
description: Recompute the measured data on the cracktro "Grade the session, not just the answer" slide and update deck/the-grader-catalog.js.
---

# Refresh "Grade the session, not just the answer"

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck/the-grader-catalog.js` whole; `grep -n`, then `view_range`.

## Workflows mined

None: the slide counts the built-in grader registry, not workflow runs. Graders run in every workflow's conclusion job over its Unified Agent Session (UAS).

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| (none; registry only) | `$REPO` | unit chart cells | `actions/setup/js/builtin_graders.json` IDs and `actions/setup/js/default_graders.json` |

## 1. Slide

- Marker: `// The Grader Catalog:` (`grep -n "// The Grader Catalog" docs/public/cracktro/deck/the-grader-catalog.js`). CSS prefix `gcat-`. Group `engineering`, `under: "experiments"`, pinned `id: "the-grader-catalog"` (`#the-grader-catalog` in `slides.md`).
- Data lives in that block only:
  1. `CATS` (7 categories, one per question in `Q`) and `G` rows `[id, name, category, provenance, default?, measures, unit, computed as, UAS evidence, [paper, locator], relationship]`; `CTX` rows are pushed into `G` as category 6 (Context & memory).
  2. `SAY` and the callouts derive `N`, `defs.length` and `nModel` from `G`; no number is typed by hand.
  3. `.gcat-foot`: `registry snapshot <date>`.
  4. `notes:` string: no counts or dates (durable); recheck its claims (none calls a model, defaults vs opt-in).
- Elsewhere: the `content-rules.md` Exception bullet "the Grade the session, not just the answer slide (`gcat-` classes)".
- The session strip is schematic (seeded ticks); its label and the footer say so.

## 2. Window & snapshot

- No window: a registry snapshot. Baseline: 29 Dec 2026 (default allowlist grew from 10 to 70 on 7 Dec 2026, #85588; the 6 Dec 2026 snapshot showed 10 defaults).
- Roll forward: set the footer and notes snapshot to the day you rerun the helper.

## 3. Sources

- `actions/setup/js/builtin_graders.json`: one key per built-in grader (name, description, unit, direction, threshold, research).
- `actions/setup/js/default_graders.json`: the shared runtime and compiler allowlist.
- `docs/src/content/docs/specs/graders-specification.md`: "Graders compute deterministic execution metrics without additional model calls." (the zero-model-calls peak).
- Per-grader cards: `docs/src/content/docs/experimental/grader-catalog.md`, `trace-graders.md`, `grader-registry-inventory.md`, `context-research-graders.md`.
- Categories are the slide's editorial classification by the question each grader asks; no repository file defines them.

## 4. Queries

```bash
node docs/src/cracktro/refresh/grade-the-session-not-just-the-answer.mjs > "$TMPDIR/gcat.json"; echo "exit=$?"
```

Local, read-only (evaluates only the slide's data block in a `vm` sandbox). Output: `registry`, `slide`, `defaults`, `optIn`, `callModel`, `byCategory[]` (`graders`, `defaults`), `byProvenance`, `drift` (`missing`, `extra`, `defMismatch`, `noModelClaimFound`). Exit 1 on drift.

Slide snapshot (29 Dec 2026): registry 77, slide 77, defaults 70, opt-in 7, callModel 0; by question 9 / 8 / 5 / 7 / 12 / 9 / 27 (defaults 9 / 6 / 5 / 6 / 8 / 9 / 27); provenance native 12, adapted 23, inspired 30, related 11, direct 1. The opt-ins are the graders that need a reference trajectory, reference patch, configured constraints or a process model. The slide and its voice track do not update automatically when the current allowlist changes; the helper reports that drift.

## 5. Update steps

1. `drift.missing`: add a `G` (or `CTX`) row per new id. Pick the category by the question it asks; fill unit, formula, UAS records and provenance from the docs above. `drift.extra`: delete the row.
2. `drift.defMismatch`: fix the row's default flag (5th field).
3. `noModelClaimFound: false`: the spec changed; recheck whether any grader calls a model, then fix the peak (`nModel`, `SAY[2]`, callout, Captions) or drop it.
4. Update the footer snapshot, the `content-rules.md` Exception bullet and this plan's baseline.
5. If a column outgrows the chart (tallest column `ceil(n / WIDE)` rows above `BASE`), adjust `WIDE`/`BASE` and re-preview.
6. When counts change the Captions in `slides.md`, rebuild the voice (`voice.md`).

## 6. Validation

- Helper exits 0; `node --check docs/public/cracktro/deck/the-grader-catalog.js`.
- Preview `#the-grader-catalog` per SKILL.md Preview loop; `.stage` screenshot at step 2 (peak) and the last step; open one cell and the evidence dialog.
- `node .github/scripts/prepare_cracktro.mjs --tool evidence` (Show evidence pin) and the content rules.

## 7. Pitfalls

- `G` rows span lines and `CTX` rows are appended with a computed shape: never regex-parse them; use the helper.
- Defaults are listed separately from the registry metadata in `default_graders.json`.
- The registry docs may lag the JSON (the catalog intro counted 35); the JSON is the source of truth.
