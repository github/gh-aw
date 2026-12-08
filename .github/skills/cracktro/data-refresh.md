# Cracktro data-slide refresh convention

Load when adding, changing or refreshing a slide that shows measured data.

Every slide that shows measured data has a refresh mini skill. Load only the one for the slide you are refreshing.
For a slide with a `## Story` section, read that section for its thesis and reconsider conditions; keep it after the refresh procedure so long dossiers cannot push queries, update steps or validation beyond the 8,000-byte prompt-file prefix.

## Convention (required for any new or changed data slide)

- **Files:**
  - Plan: `refresh/<slug>.md`, where the slug is the kebab-case slide heading with no slide number (for example `scan-fix-learn`).
  - Location: the `refresh/` folder beside the layout's `slides` file (resolve it from `.github/cracktro.md`; never assume a path), never the skill folder: an installed skill is overwritten by `gh skill update`. Plans and per-slide helpers live there and source the shared helpers from the installed skill.
  - Optional helper: `refresh/<slug>.sh` or `.mjs`. It must be read-only (gh, git and jq only), use no secrets, and print JSON. Run it once and confirm it reproduces the baseline.
- **Repository:** never hard-code the slug. Commands write `-R "$REPO"`, `repos/$REPO/...` and `repo:$REPO` (double-quoted so it expands) after `. .github/skills/cracktro/refresh/repo.sh`; per-slide helpers live outside the skill, so they reach its `refresh/` by a path relative to their own file (`<rel>`): `.sh` helpers `. "$(dirname "${BASH_SOURCE[0]}")/<rel>/refresh/repo.sh"`, `.mjs` helpers `import { repo } from "<rel>/refresh/repo.mjs"` (only helpers inside the skill's `refresh/` use `./repo.mjs`), and call `repo()` only on paths that need it (importing has no side effects). Both resolve `$REPO`, `$GH_REPO`, `$GITHUB_REPOSITORY`, `gh repo view`, then the `origin` remote. The `Repo` column says `$REPO`; name another repository only when the slide measures it (`scan-fix-learn`).
- **Front matter:**
  - `name: cracktro-refresh-<slug>`
  - `description: Recompute the measured data on the cracktro "<Title>" slide and update deck.js.`
- **Sections, in this order:**
  - `## Workflows mined`: a table with columns `Workflow file | Repo | Role in the slide's flow | Signal mined`. Add one row per agentic workflow whose output was counted, including indirect ones (assigners, reviewers identified by footer). Use the real file name and check that it exists. Add a "Copilot coding agent (not a workflow)" row when its work is counted.
  - `## 1. Slide`: the `// <Title>` marker, the CSS prefix, and the exact constants and strings that hold data.
  - `## 2. Window & snapshot`: the window dates, the snapshot date, and how to roll them forward.
  - `## 3. Sources`
  - `## 4. Queries`: exact copy-paste commands with their filters, the output shape, and the current values as a baseline.
  - `## 5. Update steps`: numbers, the window label on the slide, the speaker notes (they must still match `/illustrative|synthetic|simulated/i`), and the slide's Exception bullet in `content-rules.md`.
  - `## 6. Validation`: `node --check`, a preview screenshot, and the content rules.
  - `## 7. Pitfalls`: result caps (for example gh search stops at 1,000), fuzzy title search (filter with `startswith`), and any number that does not reproduce, with the reason.
  - `## Story` (required for slides built or reworked with `storytelling.md`; optional otherwise): one fenced
    block with info string `json story` holding the slide's dossier. Keep this after every refresh procedure section.
- **Length and style:** about 150 lines at most; imperative and token-efficient.
- **Story on refresh:** follow `storytelling.md` "Refresh policy": update the `## Story` evidence values and
  windows, keep the narrative while its thesis and beats stay true, and rerun the story stages when a
  `reconsider` condition fires or new evidence contradicts the thesis. Run
  `node .github/skills/cracktro/story/check.mjs` (exit 0).
- **The slide** must state its data window and snapshot date in a caption or panel label.
- **When adding or changing a data slide:** write or update its refresh skill and its Exception bullet in `content-rules.md` in the same change, and add a row to the table below. When a refresh shows that a published number is wrong (for example because of a result cap or a parsing bug), fix the slide, its notes, its `content-rules.md` Exception bullet and the plan's baseline together.
- **Repo widgets** (`repoWidget(id, name, stars, cls)` in `deck.js`, used on Ponytail Reviewer, Read the hits, not the files and Skills): the slide shows the hard-coded `stars` default and fetches the live count on https pages only. Refresh the default with `gh api repositories/<id> --jq .stargazers_count` and update the snapshot date in the slide's Exception bullet.

The wizard is not a slide: refresh it with `refresh/wizard.md`.
Show evidence excerpts are not measured data: add, check and re-pin them with `refresh/evidence.md`.

Paths below are relative to the folder holding the layout's `slides` file.

| Slide | Refresh skill |
|---|---|
| Human Agent Processes | `refresh/human-agent-processes.md` |
| Pull Request Review² | `refresh/pr-review-squared.md` |
| Daily Improvers | `refresh/daily-improvers.md` |
| Merge fast, unslop daily | `refresh/merge-fast-unslop-daily.md` |
| Issue Monster | `refresh/issue-monster.md` |
| Research · Assign · Observe | `refresh/research-assign-observe.md` |
| Hunt · Falsify · Fix | `refresh/hunt-falsify-fix.md` |
| Explore · Reuse · Lint | `refresh/explore-reuse-lint.md` |
| Spec · Model · Test | `refresh/spec-model-test.md` |
| Decide · Draft · Record | `refresh/decide-draft-record.md` |
| PR Sous Chef | `refresh/pr-sous-chef.md` |
| Spec-driven testing | `refresh/spec-driven-testing.md` |
| Docs that heal | `refresh/docs-that-heal.md` |
| Multi-device tester | `refresh/multi-device-tester.md` |
| Findings that land | `refresh/findings-that-land.md` |
| Personas · Probe · Patch | `refresh/personas-probe-patch.md` |
| Personas test the guide. Agent fixes it. | `refresh/personas-probe-patch.md` (step 5.6) |
| Workflows evolve. Runs select. | `refresh/workflows-evolve-runs-select.md` |
| Chaos PR Bundle Fuzzer | `refresh/chaos-pr-bundle-fuzzer.md` |
| Scan · Fix · Learn | `refresh/scan-fix-learn.md` |
| CLI vs MCP | `refresh/cli-vs-mcp.md` |
| Terminal Stylist | `refresh/terminal-stylist.md` |
| Delight | `refresh/delight.md` |
| Skills in review | `refresh/skills-in-review.md` |
| Instructions Janitor | `refresh/instructions-janitor.md` |
| Ponytail Reviewer | `refresh/ponytail-reviewer.md` |
| Inlined Skills & Agents | `refresh/inlined-skills-agents.md` |
| It’s ok to say no(op) | `refresh/its-ok-to-say-noop.md` |
| Fuzzy schedules | `refresh/fuzzy-schedules.md` |
| Week of daily runs | `refresh/week-of-daily-runs.md` |
| Token efficiency is security | `refresh/token-efficiency-is-security.md` |
| From Delivery to Value | `refresh/from-delivery-to-value.md` |
| Deliver · Accept · Attribute | `refresh/deliver-accept-attribute.md` |
| Delivered is not adopted | `refresh/delivered-is-not-adopted.md` |
| Continuous Web Accessibility | `refresh/continuous-web-accessibility.md` |
| Road to GA | `refresh/road-to-ga.md` |
| Instrument · Debug · Repeat | `refresh/instrument-debug-repeat.md` |
| Grade the session, not just the answer | `refresh/grade-the-session-not-just-the-answer.md` |

