---
name: cracktro-refresh-road-to-ga
description: Recompute the measured data on the cracktro "Road to GA" slide and update deck/road-to-ga.js.
---

# Refresh: Road to GA

Recompute the milestone dates and daily commit counts from git, then patch `deck/road-to-ga.js`. Read-only; edit only the files listed in step 5.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/release.md` | `$REPO` | cuts the `v*` version tags on the timeline | tag creator dates (`git for-each-ref`) |
| (every merge to main) | `$REPO` | the activity grid beside the timeline | first-parent commits on `main` per day |

## 1. Slide

- Marker: `grep -n "// Road to GA:" docs/public/cracktro/deck/road-to-ga.js`, then `view_range`
- Id `road-to-ga`, `group: "data"`, CSS prefix `rtg-`; the timeline is the runtime `aw.history` (`hs-` classes).
- Data: `events` passed to `aw.history` (`date`, `title`, optional `sub`, `big` for announcements).
- Activity grid: `aw.activity({ start, counts, caption, unit })` (`ac-` classes), `counts` a comma-separated string of one count per day from `start`; `onProgress` passes the playhead date to `act.show`.
- Strings: kicker `Measured · gh-aw git tags, Aug 2025 – Oct 2026`, footer `Source: git log on main and <N> v* version tags; gaps compressed`, and the `notes` "What: Measured: ..." sentences (same window, tag count and commit total).
- The preview and GA dates come from `MILES` on the First commit to GA slide (`// First commit to GA`); keep both slides in step.

## 2. Window & snapshot

- Window: first commit (12 Aug 2025) to GA (28 Oct 2026). The window is fixed by those two events; a refresh only rechecks the dates and the tag count.
- To extend past GA, add events after it and move the kicker end month, footer count and notes together.

## 3. Sources

- Git history of `$REPO` (public): the root commit date, `docs/astro.config.mjs` creation date, `v*` tag creator dates and first-parent commit dates on `main`.
- Announcements (technical preview, public preview, GA): `MILES` on First commit to GA; never add a date that git or a public changelog cannot confirm.

## 4. Queries

Run from a full clone (tags fetched: `git fetch --tags origin`).

```bash
. docs/src/cracktro/refresh/repo.sh
git log --reverse --format=%ad --date=short | head -1                                    # first commit
git log --diff-filter=A --format=%ad --date=short -- docs/astro.config.mjs | tail -1     # docs site
for t in v0.0.21 v0.10.0 v0.20.0 v0.30.0 v0.40.0 v0.50.0 v1.0.0; do
  printf '%s ' "$t"; git log -1 --format=%ad --date=short "$t"; done                    # tag dates
git tag -l 'v*' | wc -l                                                                  # footer count
git for-each-ref --format='%(creatordate:short)' 'refs/tags/v*' | awk '$1<="2026-10-28"' | wc -l  # in window
# activity grid: one count per day, zeros included, 2025-08-12..2026-10-28
git log --first-parent origin/main --format=%ad --date=short --since=2025-08-11 --until=2026-10-29 \
  | awk '$1>="2025-08-12" && $1<="2026-10-28"' | sort | uniq -c | awk '{print $2, $1}' > "$TMPDIR/daily.txt"
node -e 'const m=new Map(require("fs").readFileSync(process.env.TMPDIR+"/daily.txt","utf8").trim().split("\n").map(l=>l.split(" ")));
  const o=[];for(let t=Date.parse("2025-08-12");t<=Date.parse("2026-10-28");t+=864e5)o.push(+(m.get(new Date(t).toISOString().slice(0,10))||0));
  console.log(o.length,o.reduce((a,b)=>a+b),o.filter(x=>!x).length);console.log(o.join(","))'   # days, total, zero days; counts
```

Baseline (December 2026): first commit 2025-08-12; docs 2025-09-11; v0.0.21 2025-08-13, v0.10.0 2025-09-29, v0.20.0 2025-10-12, v0.30.0 2025-11-18, v0.40.0 2026-02-02, v0.50.0 2026-02-23, v1.0.0 2026-10-26; 549 `v*` tags, 534 up to GA (about 1.2 a day, which the second caption states as "more than once a day on average"); 443 days, 18,045 first-parent commits on main, 8 days without one (the third caption's "almost every day").

## 5. Update steps

1. Patch the `events` dates; keep `big: true` only on announcements. Replace the `counts` string and `start` with the query output.
2. Update the footer count and the notes sentences, including the commit total (they must still start "What: Measured:").
3. If the per-day rate falls to one or less, rewrite the second caption in `slides.md` and rebuild its voice clip (`voice.md`); likewise the third caption if more than a few days a month have no commit.
4. Update this slide's Exception bullet in `content-rules.md` and the baseline above.

## 6. Validation

- `node --check docs/public/cracktro/deck/road-to-ga.js`.
- Preview `#road-to-ga`, press End, screenshot `.stage`: cards must not overlap and the big month date must read Oct 2026.
- Re-read `content-rules.md`: no SHAs, no people, no URLs.

## 7. Pitfalls

- `git tag | wc -l` also counts non-release tags (`gh-aw/work-queue/...`, contract bridges); count only `v*`.
- Shallow or tagless clones print nothing; fetch tags first.
- Count first-parent commits only: merged branches otherwise add their inner commits, and dates are author dates (UTC offsets can shift a commit by a day).
- Tag creator date is the tagging day, which can differ from the release announcement by a day.
