---
name: cracktro-refresh-instrument-debug-repeat
description: Recompute the measured data on the cracktro "Instrument · Debug · Repeat" slide (Go Logger cohort and pkg/ logger grid) and update deck/instrument-debug-repeat.js.
---

# Refresh: Instrument · Debug · Repeat

Recompute with `instrument-debug-repeat.mjs`, then patch `deck/instrument-debug-repeat.js`. Read-only on GitHub; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/go-logger.md` | `$REPO` | daily instrumentation (manifest → ≤ 5 Go files → build/fmt → PR) | `[log] ` PRs with footer `gh-aw-workflow-id: go-logger`, merged flag, files; the manifest predicate reproduced on the checkout |

## 1. Slide

- Marker `// Instrument · Debug · Repeat` (`group: "process"`, `under: "improvers"`), CSS prefix `idr-`.
- `const D = {...}`: `codes` (one char per non-test Go file under `pkg/`, grid order: `a` no `logger.New`, `b` named logger, `c` literal `var log = logger.New`; upper case = touched by a cohort PR), `dirs` (directory runs for the hover), `sections`, `latest` (grid indices of the latest PR's files), `files` (changed files per session, cohort order).
- Card text: SESSION (latest date, files, lines, log calls, logger declarations), LOGBOOK (window, merged, touches, unique files, lines), REGISTER (flagged, misread), RECOVERY (illustrative DEBUG rerun; "unknown, not 0").
- Bottom caption `.idr-cap` (snapshot and window) and the notes sentence starting "Measured" (keep "illustrative").

## 2. Window & snapshot

- `[log] ` PRs created 20 Oct to 4 Dec 2026; `pkg/` snapshot 5 Dec 2026.
- Roll forward by passing a new `TO` (keep `FROM` unless the slide's window label changes). The schedule is daily, but not every day yields a PR; never claim one per day.

## 3. Sources

- Cohort (17, all merged): #71327, #71541, #71993, #72299, #73689, #74375, #74649, #74728, #75592, #75813, #76117, #77033, #78903, #79408, #80223, #81517, #83635.
- Changed files per session: 3,5,5,5,5,2,2,4,5,5,5,5,1,1,1,5,2 (61 touches, 57 unique files); +324 lines.
- Latest #83635 (merged 3 Dec 2026): `pkg/bom/export.go`, `pkg/bom/validate.go`, +17 lines, 5 log calls, `bom:export` and `bom:validate`.
- Manifest predicate: `.github/workflows/go-logger.md` lines 59–63 (`grep -q "var log = logger.New"`); prompt line 263 asks for `var log = logger.New("pkg:filename")`.
- Creation PR #2084 is prompt provenance only; see `workflow-prompts.md`.

## 4. Queries

```bash
node docs/src/cracktro/refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 > "$TMPDIR/idr.json"
jq -c 'del(.grid.codes, .grid.dirs)' "$TMPDIR/idr.json"
```

Baseline: `opened 17, merged 17, touches 61, uniqueFiles 57, additions 324; grid files 2161, declared 863, fixtures 257, recognised 2, flagged 2159, misread 861; latest 2 files, +17, 5 log calls`.

## 5. Update steps

Replace `D` in the slide with `grid.codes`, `grid.dirs`, `grid.sections`, `grid.latest` and `sessions[].files`; update the card numbers, `.idr-cap`, the notes "Measured" sentence, the slides.md Captions if a number they cite changes (then rebuild the voice), the `idr-` Exception bullet in `content-rules.md` and the Story dossier below (`evidence[]` values, windows, snapshot; test `reconsider[]`).

## 6. Validation

`node --check docs/public/cracktro/deck/instrument-debug-repeat.js`; `node .github/scripts/prepare_cracktro.mjs --tool story`; `node .github/scripts/prepare_cracktro.mjs --tool evidence`; `.stage` screenshots of each beat (arrow keys step them); content rules (no PR numbers, people or URLs on the slide).

## 7. Pitfalls

- `in:title "[log]"` is fuzzy: the script keeps only `startswith("[log] ")` and throws if any remaining PR lacks the go-logger footer; investigate and exclude it explicitly rather than counting it.
- Search stops at 1,000 results; keep windows small.
- Touches are not unique files; added lines include imports and declarations.
- Coverage (`declared`) is shared repository state, not Go Logger's outcome.
- `flagged` reproduces the predicate on the checkout, not a captured run manifest; the 40-file candidate cap, new-file priority and the processed-files cache bound what the agent sees.
- Go allows one package-level `log` per package, so sibling files share it and log without declaring; some touched files therefore read `a`.
- One PR (#75592) carried a threat-detection tooling warning, which is not a security finding; do not describe the cohort as "clean".
- Debugging use of the logs is unknown, not zero.

## Story

```json story
{
  "id": "instrument-debug-repeat",
  "workflows": [
    "go-logger"
  ],
  "status": "measured",
  "intent": {
    "source": "prompt",
    "provenance": [
      "creation PR body, 'Original prompt' block (merged 2025-10-21; PR number in workflow-prompts.md Exact references, go-logger row)",
      "creation PR body, 'Validation Steps' section (DEBUG=* ./gh-aw compile dev)",
      ".github/workflows/go-logger.md at 14535ad (2026-12-04): front matter (no intent: field), pre-flight manifest step, prompt body",
      "refresh/instrument-debug-repeat.md (cohort, baselines, pitfalls)",
      "slides.md '### Instrument · Debug · Repeat {#instrument-debug-repeat}' Summary and Captions"
    ],
    "problem": "Many Go files under pkg/ had no namespaced debug logger or too few log calls, so a DEBUG-scoped rerun had little branch and state to show when something failed silently (inferred from the prompt and the PR's 'Why This Matters').",
    "outcome": "Go files in pkg/ carry meaningful, side-effect-free debug log calls under pkg:filename namespaces, so maintainers and agents can troubleshoot with DEBUG=<namespace> instead of adding code.",
    "mechanism": "A daily (and manually dispatchable) run builds a deterministic manifest of candidate files, lets the agent edit at most five non-test Go files to add a logger and log calls, validates with make build && make fmt, and opens one '[log] ' pull request for human review.",
    "beneficiaries": "gh-aw maintainers and contributors who debug the CLI and compiler, and the agents that debug workflows with DEBUG-scoped reruns.",
    "success": [
      "At most five files per pull request, no _test.go files, logger declared where missing (explicit, prompt)",
      "Log arguments compute nothing and cause no side effects (explicit, prompt)",
      "Messages are meaningful and follow the AGENTS.md logger convention (explicit, prompt)",
      "The pull requests get merged (implicit)",
      "The added logs are used when debugging (implicit; the purpose stated in the creation PR)"
    ],
    "questions": [
      "Do the '[log] ' pull requests get merged?",
      "Does the workflow's own measure of files still needing a logger reflect the repository's actual logger coverage?",
      "Is there attributable evidence that the added logs were used in a debugging session?"
    ],
    "evolution": [
      {
        "when": "2025-10-21 (creation PR)",
        "change": "Created from the prompt; validation ran make build and DEBUG=* ./gh-aw compile dev to exercise the new logs."
      },
      {
        "when": "between 2025-10-21 and 2026-12-04 (exact commits not recovered: shallow clone, history API call not permitted in this session)",
        "change": "Validation narrowed to make build && make fmt (no DEBUG run); a deterministic pre-flight manifest with a 40-file candidate cap, cache-memory skip logic, a terminal-outcome rule (create_pull_request, noop or report_incomplete) and three evals were added."
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Daily schedule plus workflow_dispatch; pre-flight manifest; at most five non-test Go files per run; make build && make fmt; create-pull-request with title prefix '[log] ' and labels enhancement, automation.",
      "source": ".github/workflows/go-logger.md at 14535ad (front matter and prompt body)"
    },
    {
      "id": "e2",
      "level": "mechanism",
      "claim": "The creation prompt asked for at most five files per PR, logger declarations where needed, no test files, side-effect-free arguments and meaningful messages; the creation PR validated with a DEBUG=* run, which the current source no longer does.",
      "source": "gh pr view 2084 -R $REPO --json body ('Original prompt' and 'Validation Steps'), compared with go-logger.md at 14535ad"
    },
    {
      "id": "e3",
      "level": "outcome",
      "claim": "Every '[log] ' pull request with the go-logger footer created in the window merged.",
      "value": "17/17",
      "source": "refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (opened, merged; the script throws on any PR without the go-logger footer)",
      "window": "2026-10-20..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "Merged is delivery, not adoption of the logs in debugging; title search is fuzzy (47 raw hits) and filtered to the literal prefix plus footer."
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "The 17 merged PRs summed 61 changed-file touches over 57 unique files and +324 added lines.",
      "value": "61 touches, 57 files, +324 lines",
      "source": "refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (touches, uniqueFiles, additions)",
      "window": "2026-10-20..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "Touches, not unique files: the same file can appear in several PRs; added lines include imports and logger declarations, not only log calls."
    },
    {
      "id": "e5",
      "level": "outcome",
      "claim": "The window splits into an earlier 13/13 (52 touches, +280 lines, 20 Oct to 18 Nov) and a follow-up 4/4 (9 touches, +44 lines, 19 Nov to 4 Dec): the pattern held after the first measurement.",
      "value": "13/13 then 4/4",
      "source": "same script with windows 2026-10-20 2026-11-18 and 2026-11-19 2026-12-04 (follow-up PRs #79408, #80223, #81517, #83635)",
      "window": "2026-11-19..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "n = 4; a PR created on the last window day could still be open and is absent from search."
    },
    {
      "id": "e6",
      "level": "outcome",
      "claim": "Repository state: 863 of 2,161 non-test Go files under pkg/ declare a logger with logger.New, by any author or workflow.",
      "value": "863/2161",
      "source": "refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (grid.declared, grid.files)",
      "window": "checkout of 2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "Not attributable to go-logger: humans and other agents also add loggers; no before/after coverage series. 257 of the 2,161 files are linter testdata fixtures."
    },
    {
      "id": "e7",
      "level": "mechanism",
      "claim": "The manifest flags a file as needing a logger when it lacks the literal text 'var log = logger.New'; only 2 files contain it (pkg/connectors/parse.go and the logger package's doc file), so the predicate flags 2,159 of 2,161 files, including 861 that already declare a named logger.",
      "value": "2159/2161 flagged; 861 false positives",
      "source": "go-logger.md lines 59-63 (Show evidence pin); refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (grid.recognised, grid.flagged, grid.misread)",
      "window": "checkout of 2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "Reproduces the predicate on the checkout, not a captured run manifest; the 40-file candidate cap and new-file priority still bound what the agent sees."
    },
    {
      "id": "e8",
      "level": "activity",
      "claim": "Latest session in the cohort: 2 files in pkg/bom, +17 lines, 5 log calls, declaring var exportLog = logger.New(\"bom:export\") and var validateLog = logger.New(\"bom:validate\"), merged 3 Dec 2026; the workflow's own newest loggers stay on its register's list.",
      "value": "2 files, +17 lines, 5 log calls",
      "source": "refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (latest: gh pr diff 83635)",
      "window": "single PR merged 2026-12-03",
      "snapshot": "2026-12-05",
      "uncertainty": "Chosen as latest, not typical; sessions range 1-5 files and +7 to +43 lines."
    },
    {
      "id": "e9",
      "level": "outcome",
      "claim": "No attributable use of the added logs in a debugging session was found: an issue/PR search for the namespace file compiler_yaml_header returned 0, and a DEBUG= search returned fuzzy matches on the word debug rather than citations of go-logger namespaces.",
      "source": "gh api search/issues q='repo:$REPO \"compiler_yaml_header\" is:issue|is:pull-request created:2026-11-18..2026-12-04' (0 and 0); q='repo:$REPO \"DEBUG=\" is:issue|is:pull-request created:2026-10-20..2026-11-18' (1,935 and 143 fuzzy hits, sampled titles unrelated)",
      "uncertainty": "Unknown, not zero: search tokenization missed even the latest cohort PR's own title, which names that file, debugging often happens in private terminals or agent sessions that leave no public trace, and no gh aw audit search over agent sessions was run."
    },
    {
      "id": "e10",
      "level": "activity",
      "claim": "One cohort PR carried a threat-detection tooling warning (not a security finding), so the cohort is not described as clean.",
      "source": "refresh/instrument-debug-repeat.md Pitfalls (PR #75592)"
    },
    {
      "id": "e11",
      "level": "mechanism",
      "claim": "The prompt asks for var log = logger.New(\"pkg:filename\"), but Go allows one package-level identifier log per package, so sibling files share it (pkg/connectors/lower.go calls log.Printf without declaring it) and every other file needs a named logger the predicate cannot match: it can recognise at most one file per package.",
      "source": "go-logger.md line 263; pkg/connectors/parse.go and lower.go at the 2026-12-05 checkout; Go spec, package block declarations",
      "snapshot": "2026-12-05"
    },
    {
      "id": "e12",
      "level": "activity",
      "claim": "Of the 56 touched files that still exist, 38 now declare a logger; the other 18 log through a sibling file's package logger (for example actionPinsLog), so they declare none themselves.",
      "value": "38/56",
      "window": "checkout of 2026-12-05",
      "source": "refresh/instrument-debug-repeat.mjs 2026-10-20 2026-12-04 (grid codes: upper-case b/c vs a)",
      "snapshot": "2026-12-05",
      "uncertainty": "One touched file was later removed; per-file declaration is a proxy for instrumentation, not a count of log calls."
    }
  ],
  "narrative": {
    "patterns": [
      "irony",
      "accumulation",
      "unfinished"
    ],
    "thesis": "Go Logger merged all 17 [log] PRs since 20 Oct, yet its manifest still flags 2,159 of 2,161 Go files as unlogged, its own newest loggers included, and no debugging session on record traces to its logs.",
    "structure": "recognition",
    "techniques": [
      "extended-metaphor",
      "irony",
      "juxtaposition",
      "metonymy",
      "specificity"
    ],
    "limits": [
      "Merged PRs show delivery, not a debugging speedup or any use of the logs (e3, e5, e9).",
      "File touches are not unique files; added lines include imports and declarations (e4).",
      "Logger coverage (863/2,161) is repository state shared by many authors, not this workflow's outcome (e6).",
      "The 2,159 figure reproduces the manifest predicate on one checkout, not a captured run manifest; the 40-file cap still bounds what the agent sees (e7).",
      "Absence of debugging evidence is unknown, not zero: public search is fuzzy and most debugging leaves no public record (e9).",
      "Small follow-up sample (n = 4) and a tooling warning on one cohort PR (e5, e10).",
      "Exact dates of the validation and manifest changes were not recovered (shallow clone).",
      "The predicate's blindness is structural (one log per package, e11), not a counting slip: the irony is in the tool's measure, not the agent's work."
    ],
    "beats": [
      {
        "assertion": "Each daily session picks at most five Go files from a precomputed manifest and adds side-effect-free log calls under named loggers; the latest added bom:export and bom:validate.",
        "evidence": [
          "e1",
          "e2",
          "e8"
        ],
        "visual": "SESSION card with the two logger declarations; their two dots in pkg/* fill and ping on the file grid."
      },
      {
        "assertion": "Every one of those pull requests merged: 17 of 17, 61 file touches over 57 files, +324 lines.",
        "evidence": [
          "e3",
          "e4",
          "e5",
          "e12"
        ],
        "visual": "LOGBOOK card: 17 bars (files per session), each ticked; every touched dot on the grid fills."
      },
      {
        "assertion": "Yet the manifest recognises only the literal var log declaration, which Go allows once per package, so it flags 2,159 of 2,161 files, including 861 that already declare a named logger.",
        "evidence": [
          "e6",
          "e7",
          "e11"
        ],
        "visual": "REGISTER card with the grep predicate; an orange slash blinks over the 861 ringed-but-misread dots (colour plus strike)."
      },
      {
        "assertion": "Whether the added logs shortened any debugging session is not on record: delivery is measured, recovery is unknown.",
        "evidence": [
          "e9",
          "e10"
        ],
        "visual": "RECOVERY card (illustrative DEBUG rerun) reading 'saves on record: unknown, not 0' and 'the logbook shows delivery, not a debugging speedup'."
      }
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Delivered vs. counted",
      "metaphor": "none",
      "mechanics": "Assertion-evidence slide: a tally of 17 merged PRs juxtaposed with a 2,161-cell coverage bar and the manifest's 2,159 flag count; Show evidence opens the grep predicate.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 3,
        "surprise": 1,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "selected": false
    },
    {
      "stars": 7,
      "name": "Test points on the board",
      "metaphor": "Circuit-board test points probed with a multimeter",
      "mechanics": "Files are boards; each session solders up to five test points (log calls); a DEBUG probe lights the points under one namespace; the inspection sheet only recognises one pad shape and marks almost every board untested.",
      "scores": {
        "intent": 2,
        "mapping": 2,
        "evidence": 2,
        "surprise": 2,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 3
      },
      "selected": false
    },
    {
      "stars": 9,
      "name": "The ringing station",
      "metaphor": "Bird-ringing station with a ring register and recovery reports",
      "mechanics": "Files are birds in a flock grid; each daily session rings at most five with a stamped namespace; the register overlay reveals it reads only one ring stamp; the recovery counter (logs used in debugging) stays unknown; the audience hovers a bird to read its stamp.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 3,
        "comprehension": 2,
        "originality": 3,
        "feasibility": 3
      },
      "selected": true,
      "rationale": "It beat the test-points board because ringing carries the whole thesis: a ring has value only when recovered, which maps the unknown debugging payoff honestly, and a register that misreads ring stamps maps the manifest predicate exactly. The test-points world centres on the DEBUG probe, which is the slide's illustrative half, not its measured finding."
    },
    {
      "stars": 11,
      "name": "The night-shift observatory",
      "metaphor": "Planetarium star catalogue",
      "mechanics": "An exhibit dome where 2,161 files are stars; each night the telescope catalogues up to five; visitors point a DEBUG torch at a constellation (namespace) to see which stars answer; the printed catalogue recognises one naming scheme and lists almost every star as uncatalogued.",
      "scores": {
        "intent": 2,
        "mapping": 2,
        "evidence": 2,
        "surprise": 3,
        "comprehension": 1,
        "originality": 3,
        "feasibility": 1
      },
      "selected": false
    }
  ],
  "metaphor": {
    "world": "Bird-ringing station with a ring register and recovery reports",
    "mapping": [
      {
        "source": "daily scheduled run selecting at most five files",
        "target": "a ringing session that rings at most five birds; some days ring none"
      },
      {
        "source": "logger.New(\"pkg:filename\") namespace declaration",
        "target": "a ring stamped with a unique code"
      },
      {
        "source": "reviewed and merged '[log] ' pull request",
        "target": "a session entry countersigned in the station logbook"
      },
      {
        "source": "manifest predicate grep 'var log = logger.New'",
        "target": "a register that recognises one ring stamp, so it lists 861 ringed birds as unringed"
      },
      {
        "source": "863 of 2,161 files declaring a logger, by any author",
        "target": "the share of the flock already ringed, by many stations"
      },
      {
        "source": "a DEBUG=<namespace> rerun whose stderr explains a failure",
        "target": "a recovery report, the only moment a ring pays off; none attributable on record"
      }
    ],
    "mechanics": [
      "visualization: 2,161 dots are the non-test Go files in four package sections; 863 wear a ring outline, the 2 recognised ones are squares",
      "revelation: the register beat slashes and blinks the 861 ringed-but-unrecognised dots",
      "pacing: four beats (session, logbook, register, recovery) auto-advance and step with arrow keys",
      "evidence: the recovery line reads 'unknown, not 0', and Show evidence opens the manifest grep lines",
      "interaction: hovering a dot shows its directory, logger state, whether Go Logger touched it and the register's verdict"
    ]
  },
  "layout": "Dense canvas grid: 2,161 file dots with a register overlay, plus a four-card beat panel",
  "interaction": "Hover any file dot to read its directory, logger state, Go Logger touch and register verdict; Show evidence opens the pre-flight grep predicate from go-logger.md.",
  "band": {
    "id": "continuous-improvement",
    "role": "The steady-cadence instrumenter: proves small daily PRs merge reliably, then asks whether instrumentation that merges is instrumentation that gets used."
  },
  "reconsider": [
    "Any '[log] ' PR with the go-logger footer closes unmerged in a refresh window.",
    "The pre-flight predicate in go-logger.md changes so it recognises named logger variables (e7 and the irony beat dissolve).",
    "An issue, PR or audited agent session cites a log line from a namespace added by a '[log] ' PR (add an impact entry with attribution; rewrite the final beat).",
    "Validation again runs a DEBUG-scoped command (evolution beat changes).",
    "Logger coverage moves by more than 5 percentage points from 863/2,161 (snapshot 2026-12-05)."
  ],
  "review": {
    "stage": "slide",
    "reviewer": "self",
    "scores": {
      "intent": 3,
      "mechanism": 3,
      "grounding": 3,
      "significance": 3,
      "metaphor": 2,
      "delight": 2,
      "visual": 3,
      "originality": 3,
      "honesty": 3,
      "coherence": 2
    },
    "notes": "Self-review after production against .stage captures of the beats. Grounding 3: every number is regenerated by refresh/instrument-debug-repeat.mjs, and e11 explains why the predicate misreads. Metaphor 2: the ringing world shows through ring outlines and the session/logbook/register/recovery beats rather than literal birds, keeping the data legible. Delight 2: the blink and ping are small; hover lets a viewer find their own package. Coherence 2: no deck.json, so band transitions are unchecked. The DEBUG rerun card is labelled illustrative on the slide and in the notes.",
    "tests": {
      "removal": "Without the ringing world the story stands: 17/17 merged PRs juxtaposed with a backlog predicate that flags 2,159 of 2,161 files and an unknown debugging payoff, all traced to e3–e9. Pass.",
      "substitution": "Ringing fits any tag-for-later-traceability workflow in general, but the register that reads one ring stamp and the recovery-equals-DEBUG-rerun mapping hinge on go-logger's literal grep and namespaced loggers. Pass, with moderate specificity.",
      "causality": "Thesis and beats contain no causal impact words; 'so it flags' describes the deterministic predicate (e7, e11). The recovery beat says unknown, not zero. Pass."
    }
  }
}
```
