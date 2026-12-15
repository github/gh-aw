---
name: cracktro-refresh-token-efficiency-is-security
description: Recompute the measured cards on the cracktro "Token efficiency is security" slide and update deck/token-efficiency-is-security.js.
---

# Refresh "Token efficiency is security"

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck/token-efficiency-is-security.js` whole; `grep -n`, then `view_range`.

## Workflows mined

| Workflow file | Repo | Role in the slide | Signal mined |
|---|---|---|---|
| `.github/workflows/auto-triage-issues.md` | `$REPO` | both blue cards | `gh aw logs` usage (`aic`, `aic_coverage`, `model`) per run; `secrets.OPENAI_API_KEY`, `secrets.CODEX_API_KEY` and `api.openai.com` in its compiled lock file |

The change: github/gh-aw#74199 replaced a pinned OpenAI model with cost-optimized model routing, merged 2026-11-02T21:25:41Z (commit `e389756c6e28`).

## 1. Slide

- Marker: `// Token efficiency is security:` (`grep -n "// Token efficiency is security:" docs/public/cracktro/deck/token-efficiency-is-security.js`). CSS prefix `tes-`. Group `cost`. `#token-efficiency-is-security` in `slides.md` (Notes `illustrative`: the curve and loop are illustrative).
- Data lives inside that block only:
  1. `ex("tesE1", …)`: tag, `1,894 → 219`, window line (`7 days before vs 10–16 Nov 2026 · 44 vs 48 runs`); and the `tesE1N` counter in `paint` (`1894`, `1675` = before − after).
  2. `ex("tesE2", …)`: `16 → 0` and the three `cut(…)` chips; the `tesE2N` counter (`16`).
  3. The `.tes-src` line: snapshot date.
  4. `notes:` string: repeats every number, both windows, the first post-switch week, the snapshot, and why the GitHub Next figures are not shown.
- Elsewhere: the `content-rules.md` Exception bullet "the Token efficiency is security slide (`tes-` classes)". The caption has no figures; keep it that way.

## 2. Window & snapshot

- Before: the 7 days ending at the merge. After: a steady-state week once routing settled (baseline 10–16 Nov 2026; routing settled on `gpt-6.1-terra` on 8 Nov). Do not use the first post-switch week (2–9 Nov, 621 AIC): it mixed `gpt-5.6-sol` and `gpt-5.6-luna`.
- Baseline (snapshot 2026-12-02): before 44 runs, 1,893.5 AIC; after 48 runs (5 failed runs without a usage artifact), 218.5 AIC. Lock file: 8 + 8 secret references and 2 `api.openai.com` lines before; 0 on main.
- Usage artifacts expire after 90 days: the before window becomes unrecoverable after about 2027-01-31. After that, keep the baseline numbers and do not re-pull.

## 3. Run

```bash
GH_AW="gh aw" docs/src/cracktro/refresh/token-efficiency-is-security.sh > "$TMPDIR/tes.json"
```

Runs that `gh aw logs` skips with "no artifacts found" never started the agent and cost nothing. Round to whole AIC on the slide.

## 4. Verify

- `node .github/scripts/prepare_cracktro.mjs --tool voice check` (captions unchanged by a pure data refresh).
- `cd docs && npx playwright test tests/talk.spec.ts`.
