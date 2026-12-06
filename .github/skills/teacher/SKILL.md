---
name: teacher
description: Create, update and verify interactive flashcard decks that teach a programmer one part of a codebase, given as the argument (a path, package or topic): its entities, the relations between them, and a dependency-free HTML/JS app for desktop and mobile.
argument-hint: "CODEBASE-PART (path, package or topic)"
---

# Teacher flashcards

This skill turns one part of a codebase into a flashcard deck: one card per entity (a noun of the code), then one card per entity and verb that links it to other entities. Decks run in a static, dependency-free app published at the layout's `url` (gh-aw: `https://github.github.com/gh-aw/teacher/`).

## App layout (mandatory, first)

Read `.github/teacher.md`: `app` (the app folder), `serve` (the folder a static server serves) and `url`. Missing: follow `setup.md`, confirm the layout with the user and write it. Never assume a layout. Paths below are gh-aw's; substitute yours.

## Argument

The argument names what to teach: a directory, file, package, module or topic. No argument: ask which part; never pick one. Deck id = the subject's last meaningful name in lower-case kebab-case (`pkg/workqueue` → `workqueue`). An existing `decks/<id>.js` is updated, never duplicated.

## Model

| Kind | What it is |
| --- | --- |
| `module` | package, library or component |
| `object` | thing with identity and state at run time |
| `struct` | record shape, type or schema |
| `enum` | closed set of values |
| `error` | error code or failure the code raises |
| `invariant` | rule that must always hold |
| `constant` | fixed limit or value |
| `directory`, `file` | path the code lives in, reads or writes |
| `concept` | idea the docs name |

| Verb | Card reads | Meaning |
| --- | --- | --- |
| `has-a` | has a | holds one of |
| `has-many` | has many | contains many of |
| `is-like` | is like | honest analogy |
| `implements` | implements | provides the behaviour of |
| `extends` | extends | builds on, adds to |
| `indexed-by` | is indexed by | looked up by |
| `part-of` | is part of | contained in |
| `requires` | requires | precondition or limit |
| `guarantees` | guarantees | postcondition or resulting error |
| `has-type` | has type | value or schema of |

Field limits, evidence and card order: `deck-format.md`.

## Procedure

1. Layout (above).
2. Scope: resolve the argument to files. Read READMEs and specifications first, then types, then behaviour; read large files by range.
3. Inventory entities, then relations, per `inventory.md`.
4. Run `node .github/skills/teacher/scaffold.mjs --deck <id> --deck-title <title> --subject <argument>`, then write `decks/<id>.js` per `deck-format.md` and `card-rules.md`.
5. Run `node .github/skills/teacher/check.mjs <id>` until it prints `teacher: ok`.
6. Preview and verify (Preview loop).
7. Run `make test-teacher`.

## Rules (mandatory)

- Every entity and relation cites a `path` and, for a file, an `anchor` you read in this session, never from memory. A fact without evidence is left out.
- Everything is public: no secrets, private repositories, people's names or handles.
- Never hard-code the repository slug.
- `engine/` and the app's vendored copy must stay identical (test-enforced): edit both, or rerun `scaffold.mjs`.
- Never edit the deck script tags in `index.html` by hand; `scaffold.mjs` writes them.

## Controls

- Click, tap, Space or Enter on the card: flip.
- `›`, Right arrow, swipe left: next card. `‹`, Left arrow, swipe right: previous card.
- Again (`1`) and Got it (`2`) on the back: missed cards return later in the session; known cards are stored in the browser per deck.
- Home: first card. The end panel offers Review missed, Start over and Reset progress.
- `#<deck>/<card id>` links to a card.

## Files

- `<app>/index.html`: page; loads `runtime.js`, then `decks/*.js`.
- `<app>/runtime.js`, `runtime.d.ts`: engine, copied from `.github/skills/teacher/engine`.
- `<app>/decks/<id>.js`: one deck each.
- `.github/skills/teacher/scaffold.mjs`: copies the engine, writes missing files, syncs deck tags.
- `.github/skills/teacher/check.mjs`: validates decks, evidence and deck tags.
- `.github/skills/teacher/starter/deck.js`: starter deck about the app itself.

## Reference files (load only what the task needs)

| File | Load when |
| --- | --- |
| `setup.md` | first run, no `.github/teacher.md` |
| `deck-format.md` | writing or changing a deck file |
| `inventory.md` | finding entities and relations |
| `card-rules.md` | writing or reviewing card text |

## Preview loop

1. `python3 -m http.server 4330 --bind 127.0.0.1 --directory docs/public` (the layout's `serve`).
2. Open `http://127.0.0.1:4330/teacher/#<deck>/<card id>` (the app relative to `serve`).
3. After each edit: `node --check` on the edited `.js`, then reload.
4. Check one desktop and one phone-sized viewport: no horizontal scroll, long backs scroll, buttons reachable.

## Tests

- `make test-teacher`: engine, scaffold and deck checks.
- In `docs/`: `npm run check:teacher` type-checks the engine and the decks.
