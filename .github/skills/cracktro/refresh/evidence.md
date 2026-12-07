---
name: cracktro-refresh-evidence
description: Add, check or re-pin the cracktro Show evidence excerpts (bundled YAML or Markdown from public gh-aw files) and keep their permalinks reproducible.
---

# Show evidence excerpts

Load `.github/skills/cracktro/SKILL.md` first. Never read `docs/public/cracktro/deck.js` whole; `grep -n 'evidence:'`, then `view_range`.

Every workflow story and source-backed slide needs a visible evidence button when a real public gh-aw file supports its claim. A bundled excerpt alone does not render a button: pass the config through the slide's `evidence` field (or `CracktroDeck.evidence(cfg)` for a custom placement). Every excerpt must be regenerable by `evidence.mjs`, never hand-maintained.

## 1. Rules

- Source: a public file of the deck's repository (`$REPO`) that the test allowlists (`EVIDENCE_LINK` in `docs/tests/talk.spec.ts`): `.github/workflows/` (workflows, `shared/` imports, `.lock.yml`), `.github/aw/`, `.github/agents/` or `docs/src/content/docs/`, as `.md`, `.mdx`, `.yml` or `.yaml`. Never private repos or people. Go, JS and JSON sources stay out.
- `kind`: `yaml` for frontmatter, config and lock-file lines; `markdown` for prompt, agent-instruction or docs prose. Both need the pinned code-view `href`.
- `issue`: verbatim lines of a public `$REPO` issue body (line numbers from `gh api repos/$REPO/issues/<n> --jq .body | cat -n`), `href` `https://github.com/<owner>/<repo>/issues/<n>`, `file` like `Issue #<n> body`. Issues have no commit pin: `check` compares the live body, `repin` only re-locates the lines. Add the URL to the `content-rules.md` allowlist.
- Excerpt: 3 to 10 **verbatim** contiguous lines (no edits, elisions or reindenting) so `evidence.mjs` can find it again.
- `href`: `https://github.com/<owner>/<repo>/blob/<40-hex>/<path>?plain=1#L<first>-L<last>`. `?plain=1` opens code view; the runtime rejects anything else.
- `mark`: 1 to 4 absolute line numbers carrying the slide's point; `note`: one sentence on what they do.
- Prefer the slide field `evidence: { kind, title, file, first, lines, mark, note, href }` (top-right `.evb-slot` button). Use `CracktroDeck.evidence(cfg)` only when the demo needs the button elsewhere (Patch to PR).
- Captions don't change, so no voice rebuild; add `show evidence` to the slide's Keywords in `slides.md`.

## 2. Add a panel

1. Pick the file and lines at a fixed commit: `git fetch origin && git rev-parse origin/main`.
2. Print them numbered: `git show <sha>:<path> | sed -n '<first>,<last>p' | cat -n`.
3. Insert the config after the slide's `group:` line; copy `lines` exactly (JSON-escape quotes).
4. Add `[heading, title, href]` to `EVIDENCE_PERMALINKS` in `docs/tests/talk.spec.ts`, in `deck.js` source order.
5. Run the check below.

## 3. Check (read-only)

```bash
node .github/skills/cracktro/refresh/evidence.mjs   # JSON per panel: ok | drift; exit 1 on drift
```

It finds every `evidence: {...}` and `CracktroDeck.evidence({...})` in `deck.js`, reads the pinned file (local git objects, else `gh api` raw) and compares each line. It only sees inline object literals: an excerpt held in a variable (`evidence: ev`) is not checked, so write `const ev = { evidence: {...} }.evidence;` when a slide reuses one.

## 4. Re-pin (regenerate)

```bash
git fetch origin
node .github/skills/cracktro/refresh/evidence.mjs repin origin/main   # or any ref / SHA
node .github/skills/cracktro/refresh/evidence.mjs                     # confirm all ok
```

`repin` finds each excerpt verbatim at the new commit, shifts `first` and `mark` if it moved, and rewrites `href` in `deck.js` and the same permalinks in `talk.spec.ts`. Tests derive line numbers and the short SHA from those permalinks.

- `stale`: the lines changed upstream; the old pin is kept and still valid. Either leave it, or update `lines`/`mark`/`note` from the new file (step 2.2) and repin again.
- `missing`: the file was renamed or deleted; pick a new source or drop the panel.

## 5. Validation

- `node --check docs/public/cracktro/deck.js`; the check above exits 0.
- Preview loop: open the slide, press the evidence icon button, confirm highlighted lines and that the link lands on them in code view.
- `npx playwright test tests/talk.spec.ts -g evidence` from `docs/` when the browser can run.
