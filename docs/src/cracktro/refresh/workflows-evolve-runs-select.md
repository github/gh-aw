---
name: cracktro-refresh-workflows-evolve-runs-select
description: Recompute the measured data on the cracktro "Workflows evolve. Runs select." slide and update deck/workflows-evolve.js.
---

# Refresh: Workflows evolve. Runs select.

Recompute with `workflows-evolve-runs-select.sh`, then patch `deck/workflows-evolve.js`. Read-only (git on `origin/main`); edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/go-fan.md` | `$REPO` | The evolving organism: prompt → first workflow → mutations | Commits touching the file (date, subject), first and current frontmatter |

## 1. Slide

- Heading: **Workflows evolve. Runs select.** (`group: "platform"`, main line, no `under`; id `workflows-evolve`), after the Turn Intent to Workflows column, before Turn Workflows to Value.
- Marker: `grep -n "// Workflows evolve. Runs select." docs/public/cracktro/deck/workflows-evolve.js`, then use `view_range`.
- CSS prefix: `gde-` on top of the shared guide `gd-` parts.
- Data lives in the slide block:
  - `const GENES = [[key, before, after], ...]`: eight genome lines, one per mutation, abridged from the first and current `go-fan.md`.
  - `const MUT = [[month, tag, text], ...]`: eight lineage rows (month, biology tag, paraphrased commit subject).
  - Lineage label `"Lineage \u00b7 8 of 42 commits"` and the fitness list (graders, eval, A/B, min samples) from the current frontmatter.
  - Caption (`gd-cap`): `"MEASURED · go-fan.md git history 29 Nov 2025–17 Nov 2026 (8 of 42 commits) · snapshot 2 Dec 2026 · prompt and loop illustrative"`.
  - `notes:` contains "changed through 42 commits by 17 Nov 2026".

## 2. Window & snapshot

- **All-time.** From the file's first commit (29 Nov 2025) to its last commit on or before the snapshot day. Roll it forward by passing today's date.

## 3. Sources

- `git log --follow` of `.github/workflows/go-fan.md` on `origin/main` (includes fleet-wide commits such as prompt trims or strict-mode roll-outs; that is intended: they changed the genome).
- The first and current file contents (`git show <first>:<file>`, `git show <commit>:<file>`) for the genome lines and fitness list.

## 4. Queries

```bash
git fetch origin main
bash docs/src/cracktro/refresh/workflows-evolve-runs-select.sh 2026-12-02 > "$TMPDIR/gde.json"   # omit date = today UTC
jq '{total, first, last}' "$TMPDIR/gde.json"
jq -r '.commits[] | "\(.date)  \(.subject)"' "$TMPDIR/gde.json"
```

Output: `{ "snapshot", "ref", "commit", "file", "total", "first", "last", "commits": [{date, subject}, ...] }` (oldest first; PR suffixes stripped).

Sanity baseline at the 2026-12-02 snapshot: total 42, first 2025-11-29, last 2026-11-17. The eight shown: Dec 2025 prioritize recently updated deps; Dec 2025 strict mode and firewall; Apr 2026 shared Go analysis import; May 2026 explicit cache path; May 2026 issue instead of discussion; Aug 2026 network-tool fallback; Oct 2026 A/B experiment, graders and eval; Nov 2026 economy model routing.

## 5. Update steps

1. **Counts and window:** `total`, `first`, `last` in the lineage label, caption and notes.
2. **Lineage:** keep eight rows. If a newer commit changes behaviour (not formatting or recompiles), drop the least instructive row and add it with a biology tag (selection, immunity, gene transfer, repair, mutation, adaptation, variants, metabolism, ...) and a matching `GENES` line. Keep `MUT` and `GENES` the same length and order.
3. **Fitness list:** match the current `graders`, `evals` and `experiments` frontmatter.
4. **Caption:** snapshot date and window. Keep "MEASURED ·" and "prompt and loop illustrative".
5. **Notes:** every number and date; keep "illustrative" so they match `/illustrative|synthetic|simulated/i`.
6. **`docs/src/cracktro/content-rules.md`:** update the "Workflows evolve. Runs select. slide" Exception bullet. Do not change other bullets.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/workflows-evolve.js
python3 -m http.server 4339 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4339/cracktro/#workflows-evolve
git diff -U0 docs/public/cracktro/deck/workflows-evolve.js | grep '^+' | grep -nE '[0-9a-f]{40}|github/[a-z]|https?://|\(#[0-9]+\)'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- On screen, check lineage text stays inside its rows and the ring's centre label clears the nodes at the final "today" step.
- Stop the server afterwards.

## 7. Pitfalls

- **Subjects name nothing private, but authors do:** never show commit authors, SHAs or PR numbers.
- **Recompiles are not mutations:** skip commits that only regenerate lock files or reformat.
- **Experimental badge:** the slide shows graders and experiments, so it keeps the `experiments · graders` badge listed in `pkg/workflow/data/experimental_features.json`; drop both entries if the slide stops showing them.
- **Fetch first:** the script reads `origin/main`; a stale fetch undercounts.
