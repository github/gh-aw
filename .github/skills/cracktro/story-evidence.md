# Story stage 2: mine evidence selected by intent

Load from `storytelling.md` stage 2. Input: `intent` with `questions[]`. Output: the dossier `evidence[]`
ledger. Number rules still apply: every measured figure has a query in `refresh/<slug>.md` (`data-refresh.md`),
public data only (`content-rules.md`), and anything not reproducible is dropped.

## Select, then collect

Pick the 2 to 6 signals that answer `intent.questions[]`; do not collect the same metric set for every
workflow. A review bot's story lives in review acceptance; a docs workflow's in coverage and staleness; a
security scanner's in findings verified and fixed; a dispatcher's in hand-off latency.

Reuse before querying: the slide's `refresh/<slug>.md` baselines, `inventory.json` and the raw cache in
`$TMPDIR/cracktro-default/raw/`, then the sources below.

| Source | Command (read-only) | Use for |
|---|---|---|
| Health | `gh aw health <id> --days 30 --json` | runs, success rate, failure clusters (struggle, evolution) |
| Runs and episodes | `gh aw logs <id> --start-date -30d --json` (`.runs[]`, `.episodes[]`, `.edges[]`) | cost (AIC), duration, multi-workflow episodes (hand-offs) |
| Delivery and adoption | `gh aw logs <id> --adoption --json` (`.delivery[]`, `.adoption[]`) | applied effects vs human-adopted effects |
| Operational value | `gh aw value <id> --logs-dir <dir> --json` after `gh aw logs <id> --adoption --artifacts usage,delivery,graders --output <dir>`; pass the same `<dir>` to both commands. See the `operational-value-designer` skill. | attributed value, recorded grades, attribution coverage |
| One run in depth | `gh aw audit <run> --json`, `--search "<term>"` over the unified session | a concrete episode, a turning point, a recurring obstacle |
| Outputs | `gh api`/`gh search` filtered by footer `gh-aw-workflow-id: <id>` | PRs, issues, comments, merges, time to merge |
| History | `git log` on the workflow, its prompt and the code it touches | evolution, breakthroughs, before/after |
| Artifacts | generated files, reports, discussions | discovery, specificity |

Respect caps (search stops at 1,000; tasks list at 500): window by date, batch, cache raw JSON.

## Three levels: never promote a fact

| `level` | Means | Example |
|---|---|---|
| `mechanism` | what the workflow is configured or prompted to do | `safe-outputs: create-issue` |
| `context` | repository state many authors shape; frames the story, never credited to the workflow | share of files with a logger |
| `activity` | it ran and produced something | 30 runs, 21 reports |
| `outcome` | the repository state changed | 13 PRs merged, alerts closed |
| `impact` | the change is attributable to the workflow and mattered | value report subtotal, a fix landed because of its finding |

`impact` needs `attribution` (how the link is established: footer, closing reference, `attributed_value`,
merged PR citing the finding). Absent evidence is unknown, not zero. A run success is not delivery; delivery is
not adoption; adoption is not value.

## Ledger entry

```json
{ "id": "e2", "level": "outcome", "claim": "4 of 4 third-generation issues closed by merged PRs",
  "value": "4/4", "source": "refresh/delight.md §4", "window": "2026-11-29..2026-12-04",
  "snapshot": "2026-12-04", "uncertainty": "small n; 2-day expiry closes unfixed issues" }
```

- **Absence**: searched and not found is evidence. Record the query in `source`, `"value": "unknown"` (never
  0) with its window, and say what would count.
- **Derived**: a total or rate combining entries cites them in `derived_from: [ids]`; its window spans theirs.
- **Agent-declared**: reasons a workflow writes about itself (`report_incomplete`, noop messages) are
  self-reports; say so in `uncertainty`. A red run is often a declared incomplete, not a crash: classify
  failures with `gh run view <run> -R "$REPO" --log-failed` (or `gh aw audit`) before calling them crashes.

Required: `id`, `level`, `claim`, `source`; `window` and `snapshot` for any count; `uncertainty` whenever n is
small, a cap or fuzzy filter applied, or attribution is partial. Keep contradicting evidence in the ledger: it
feeds `narrative.limits` and the Irony and Trade-off patterns. Illustrative dossiers keep `mechanism` evidence
and label every invented quantity `ILLUSTRATIVE` on the slide.
