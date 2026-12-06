---
name: cracktro-story-rank
description: Rank every slide of a cracktro deck by storytelling quality with a fixed, research-backed rubric, and pick the worst slides to remake with the cracktro data-story guides.
---

# Cracktro story rank

Rank a cracktro deck's slides by how well each tells its story, then pick the N worst for a remake. Works on any cracktro deck; resolve paths from `.github/cracktro.md` (`deck`, `slides`, `serve`) as the `cracktro` skill requires.

`rank.md` holds the rubric, flags, scores format and ranking rules. They distil `../cracktro/story-review.md`, the `../cracktro/data-stories.md` review checklist and `../cracktro/visual-language.md` into criteria judged from what the audience sees, without a story dossier. Ranking never replaces stage 7 review of a remade slide.

## Procedure

1. **Extract** what each slide shows at its first and last step. Serve the repository root (so `extract.js` is fetchable) and open the deck in a browser canvas or any page you can script:

   ```bash
   python3 -m http.server 4329 --bind 127.0.0.1 --directory .   # run async, attached
   # open http://127.0.0.1:4329/<deck>/   (gh-aw: /docs/public/cracktro/)
   ```

   In the page (keep each call short; poll, never block):

   ```js
   (0, eval)(await (await fetch("/.github/skills/cracktro-story-rank/extract.js")).text());
   CracktroRank.start();   // options: { settle, step, maxSteps, cap, only: [ids] }
   CracktroRank.state();   // poll until done (about 2 s per slide)
   CracktroRank.result();  // records; read in slices (.slice(0, 40)) when large
   ```

   Save the records as JSON in `$TMPDIR`. A full deck is a few hundred KB: rather than routing it through the agent's context, POST it from the page to a tiny local receiver.
2. **Join** each record with its `slides.md` section by Id (Summary, Captions, Visualization) and its neighbours' headings. Mark band headers (`header: true`) and the title slide (first slide); they are not ranked.
3. **Judge** every remaining slide per `rank.md`. Split them into batches of about 25 in deck order and give each batch to a fresh reviewer subagent with `rank.md`, the joined records and the calibration anchors. Each returns a scores array (`rank.md` Scores format). One reviewer per batch, never one per criterion.
4. **Rank**: merge the arrays, check them against `rank.md`'s validity rules, compute totals and sort (`rank.md` Total and order).
5. **Confirm** the bottom 1.5×N with `.stage` captures of their last step (`cracktro` Preview loop). Rescore a slide whose capture contradicts its text-only score (a strong chart the text hides, or a slide that reads well but renders broken), then re-sort.
6. **Select** the N worst. Take at most three from one band; when a band holds more, keep its three lowest, take the next slide from elsewhere and record the skipped Ids.

Keep records, scores and the ranked table in the session's files folder, never in the repository.

## Remaking the selected slides

One child session per slide (`create_session`, one slide each, so the remakes stay independent). Each kickoff gives the slide Id, its row (scores, why, fix, flags) and its neighbours, and tells the session to load the `cracktro` skill and follow, in order: `storytelling.md` (stages 3–7 for workflow slides; keep what is true), `data-stories.md` (recipes, review checklist), `visual-language.md` (≥ 3 materially different concepts, then classify the shipped slide in `#### Visualization`), `slide-patterns.md`, `content-rules.md`. Keep the slide's Id; update its `slides.md` section and voice clip in the same change; never invent data (keep measured numbers measured, label illustrative ones). After the remakes land, rerun steps 1–4 on the changed Ids and record the before and after totals.
