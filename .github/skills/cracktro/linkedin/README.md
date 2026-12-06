# LinkedIn editorial helper

`editorial.mjs` backs the [LinkedIn Editorial Agent](../../../workflows/linkedin-editorial-agent.md) workflow. Each run proposes at most one LinkedIn post and Cracktro PDF carousel, grounded in this deck, and files an issue asking a maintainer to review it and publish by hand. The workflow and helper never publish anything and need no LinkedIn credentials.

The helper uses only Node built-ins (`node:sqlite` for the ledger projection). It reads `slides.md` through `build/slides.js` and the deck URL from `.github/cracktro.md`, and writes nothing itself: ledger writes go through the workflow's `ledger_append` safe output. Tests: `node --test .github/skills/cracktro/linkedin/editorial.test.mjs` (part of `make test-cracktro-voice`).

## Commands

Each command prints JSON. `LEDGER` is the `tools.ledger` projection (`/tmp/gh-aw/ledgers/linkedin-publications/ledger.db`) or, for local experiments, a JSONL file of entries. A missing ledger counts as empty.

| Command | Purpose |
|---|---|
| `inventory` | Content slides (no band headers, title or finale) with id, section, heading, summary and keywords. |
| `list --ledger L` | Current ledger entries. |
| `select --ledger L [--seed S] [--max 12] [--min 4] [--deck-list F]` | Seeded random anchor weighted towards concepts the ledger has not covered, plus related slides from anywhere in the deck, in deck order. With `--deck-list`, each example slide brings its pattern slide, or is left out if both would exceed `--max`. Reports `novelty`, `sufficient` and a warning when the set is one consecutive run. |
| `link --slides a,b --title T [--deck-list F]` | Deterministic deep link for exactly those slides. |
| `check --ledger L --proposal F [--deck-list F]` | Validates a proposal and reports conceptual duplicates; exits 1 on a duplicate. |
| `propose --ledger L --proposal F [--date D] [--deck-list F]` | `check` plus the new entry and the `ledger_append` insert to submit. |
| `status --ledger L --id ID --status S [--issue N]` | The `ledger_append` update that sets `proposed`, `published` or `declined`. |

A proposal is `{ "title", "concept", "summary", "keywords": [], "related": [], "slides": [] }`. Slide IDs are `slides.md` Ids.

## Selection

TF-IDF vectors are built over each slide's heading, Summary and Keywords. A slide's novelty is one minus its highest cosine similarity to any ledger concept, published, proposed or declined. The anchor is drawn with weight novelty³ from a seeded RNG, so a run ID or date reproduces the same draw. Slides related to the anchor (cosine ≥ 0.12) join from any band. The result keeps deck order but is not a consecutive run of slides. The agent then curates it into a self-contained story of about 6 to 12 slides.

## Ledger and deduplication

The ledger is a `tools.ledger` table named `linkedin-publications`, keyed by `id`. It lives on the `ledgers/linkedin-publications` branch and is written only by the trusted `push_ledger_changes` job. Entry fields:

`id` (`li-<date>-<concept-slug>`), `date`, `title`, `concept`, `summary`, `keywords`, `related`, `slides`, `link`, `issue` (number or null) and `status` (`proposed` → `published` or `declined`).

Each run matches issues carrying the `<!-- linkedin-proposal: <id> -->` marker (in an inline code span) to ledger entries, binding issue numbers on the next run because issue creation is deferred. An issue closed as completed means published; closed as not planned means declined. If the ledger is ever lost, these issues remain a fallback record of past concepts.

Duplicates are judged by concept, not by slide. A proposal repeats an entry when either:

- the Jaccard similarity of their concept terms (concept, summary, keywords and related, stemmed and stop-word filtered) is at least 0.4, or
- their normalized keyword phrases overlap by at least 0.5.

Shared slides are reported but never decide, so a slide can return in a genuinely different story. Declined concepts still count as covered.

## Deep link and PDF carousel

`link` returns `<deck url>?slide=<first>&view=<base64url {"t": title, "s": [ids]}>`. This is the runtime's own custom-view format: `queryToHash` and `resolveView` in `runtime.js`. Opening it shows exactly those slides as "This view". IDs are validated against `slides.md` and sorted into deck order. With `--deck-list` (the JSON from `CracktroDeck.deck().list()`), an example slide is rejected when its parent is missing, because the runtime would drop it.

To export the PDF, open the link, press **S**, choose **PDF**, keep **This view** and click **Download PDF**. This is the existing `engine/pdf.js` writer: one 1920x1080 JPEG page per slide's final step, within LinkedIn's document-post limits. The workflow tries this in Playwright and uploads the PDF as a run artifact. If that fails, the issue gives these manual steps.

Missing capabilities, documented rather than duplicated:

- **No 4:5 layout.** PDF pages are always 16:9. A 4:5 page (1080x1350) with the slide on top and explanatory text beneath would need a page-layout option in `pdf.js` and a text source per slide (the Summary or Captions).
- **No per-slide captions** in the PDF. Slides must therefore read without narration; the post text carries the explanation.
- **No URL parameter** that opens the share dialog on the PDF tab, so export is one key press and two clicks.

## Editorial and responsible-AI policy

Based on LinkedIn's [Professional Community Policies](https://www.linkedin.com/legal/professional-community-policies) and its [AI best-practices help page](https://www.linkedin.com/help/linkedin/answer/a1481496):

- **Human in the loop.** The agent drafts and a maintainer reviews, edits and publishes. The member who posts stays responsible for the content. The agent never posts, schedules or requests LinkedIn access.
- **Grounded substance.** Every claim must come from a slide's Summary, speaker notes or cited sources. Never fabricate experiences, opinions, results, numbers or quotes. If a slide is illustrative, say so or leave its figure out.
- **No misleading attribution.** Write as the project's educational material, never as a first-person anecdote the reviewer did not live.
- **Disclosure.** The issue checklist asks the reviewer whether to disclose AI assistance. LinkedIn recommends disclosure when heavy AI reliance is not obvious, and its policies require labelling synthetic media. Slide images are original deck renders, not generated imagery.
- **No spam or bait.** At most one proposal per run, two runs a week, and conceptual deduplication. No "comment YES" prompts, artificial urgency or engagement pods. LinkedIn limits the reach of [engagement bait](https://www.linkedin.com/help/linkedin/answer/a1335776/) and [misleading content](https://www.linkedin.com/help/linkedin/answer/a1340752/), and reduces low-quality "AI slop".
- **No detection evasion.** Never rewrite text to dodge AI-content detection. [Content Credentials](https://www.linkedin.com/help/linkedin/answer/a6282984) cover images and video only, and LinkedIn cannot label all AI content, so honest disclosure is the reviewer's call.
- **Post style.** Open with a technically substantive hook. Explain one concept with concrete detail and weave in keywords naturally. Use 0 to 3 hashtags and minimal formatting, and make the post stand on its own without links. Put any links in the first comment.

## Evidence-based publishing guidance

The sources below were checked in 2026. All of them are observational benchmarks of other accounts. Treat them as editorial hypotheses to test, not as facts about LinkedIn's ranking. Samples skew towards company pages and scheduling-tool users, define engagement differently, and cannot separate format from topic or audience.

| Source | Date | Finding | Method and limitations |
|---|---|---|---|
| [Socialinsider, LinkedIn organic benchmarks](https://www.socialinsider.io/social-media-benchmarks/linkedin) | Mar 16, 2026; quarterly updates | Documents (PDF carousels) had the top engagement rate by impressions in 2025 (about 7.0% against a 5.2% average). By Q3 2026 they tie with multi-image posts. Link posts rank lowest. | About 2.45M posts from company pages with 1K–1M followers. Engagement rate = interactions ÷ impressions. Company pages only; the "2026" labels describe 2025 data; no posting-time data. |
| [Metricool, 2026 LinkedIn study](https://metricool.com/linkedin-trends-study/) ([summary](https://metricool.com/linkedin-trends/)) | Apr 14 and 16, 2026 | Carousels reach the most people (about 1,451 impressions per post). Multi-image posts have the highest engagement rate. Links cut personal-profile impressions by about 27%. About half of impressions arrive within 48 hours. | 673,658 posts from 63,108 accounts. Metricool users only; engagement definitions vary; the full report is gated; its 9–12 "high-activity window" gives no time zone. |
| [Buffer, best time to post on LinkedIn](https://buffer.com/resources/best-time-to-post-on-linkedin/) | Sep 9, 2026 | Weekday afternoons (about 3–8 p.m. local time) perform best and Wednesday is strongest. Mondays and Tuesdays are weakest, and mornings weaker than in past years. | About 4.8M posts in the poster's local time. Buffer users only; "engagement" is not defined. |
| [Buffer, how often to post on LinkedIn](https://buffer.com/resources/how-often-to-post-on-linkedin/) | Aug 28, 2025 | 2–5 posts a week is the sweet spot, with diminishing returns beyond. Carousels show much higher median engagement. Put links in comments. | 2M+ posts from 94K accounts with within-account fixed effects. Still observational and confounded. |
| [LinkedIn Help, share a document](https://www.linkedin.com/help/linkedin/answer/a523062/) | Undated ("updated 3 years ago") | PDF, PPT and DOC uploads are allowed, up to 100 MB and 300 pages. A document title is required, and viewers can download the file. | Official product documentation; no performance claims. |
| [LinkedIn creator resources](https://members.linkedin.com/create-resources) | Undated | Be authentic and specific, share expertise and ask genuine questions. | Official guidance; no length or hashtag rules. |
| [Professional Community Policies](https://www.linkedin.com/legal/professional-community-policies) and [AI best practices](https://www.linkedin.com/help/linkedin/answer/a1481496) | Undated; AI page updated 2026 | Be trustworthy: no misleading content, disclose synthetic media, no spam or artificial engagement. Members review and stay responsible for AI-assisted posts. | Policy, not measurement. |

How the workflow applies these sources:

- It prepares a document carousel rather than a link post, since documents and carousels rank highest in reach and engagement in every source.
- It proposes twice a week, inside the 2–5 per week range.
- It keeps links out of the post body.
- It suggests a Tuesday–Thursday afternoon in the audience's time zone. The workflow itself runs Tuesday and Wednesday at 9 a.m. Pacific so a reviewer has the proposal before the suggested slot.

Sources conflict on timing (Metricool's morning window against Buffer's afternoons) and on format rank (reach against engagement rate). Pick one slot, keep it for a few weeks and compare results.
