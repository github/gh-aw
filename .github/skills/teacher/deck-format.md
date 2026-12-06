# Deck format

One file per deck: `<app>/decks/<id>.js`, a classic script that calls `TeacherDeck.deck` once. `runtime.js` loads first and defines `TeacherDeck`; `index.html` loads every deck file (`scaffold.mjs` writes those tags). The file name must equal the deck `id`. Types: `runtime.d.ts` (`TeacherDeck.Deck`).

## Example

```js
// Flashcard deck for the teacher runtime (runtime.js). Format: the teacher skill's deck-format.md.
TeacherDeck.deck({
  id: "limits",
  title: "Queue limits",
  subject: "pkg/workqueue/limits.go",
  summary: "The fixed limits replay and publication enforce.",
  entities: [
    { id: "ledger-file", kind: "file", name: "work-queue.jsonl", text: "The ledger: an append-only JSONL file with one `QueueCommit` per line.", path: "pkg/workqueue/README.md", anchor: "an append-only JSONL log with one `QueueCommit` per line" },
    { id: "ledger-bytes", kind: "constant", name: "LedgerBytes", text: "`64 * 1024 * 1024`: the longest the ledger file may be.", path: "pkg/workqueue/limits.go", anchor: "LedgerBytes" },
    { id: "workqueue-dir", kind: "directory", name: "pkg/workqueue/", text: "Directory of the Go package.", path: "pkg/workqueue" },
  ],
  relations: [
    { from: "ledger-file", verb: "requires", to: "ledger-bytes", text: "The file must be at most `LedgerBytes` long.", path: "pkg/workqueue/limits.go", anchor: "LedgerBytes" },
    { from: "ledger-bytes", verb: "part-of", to: "workqueue-dir", text: "The limit is declared in the package's `limits.go`.", path: "pkg/workqueue" },
  ],
});
```

## Fields

`validate` in `runtime.js` enforces these; `check.mjs` reports every message. A text field is a string that is not blank after trimming.

| Field | Rule |
| --- | --- |
| `id` | lower-case kebab-case (`a-z`, `0-9`, single `-` between parts), at most 48 characters; equals the file name |
| `title` | text, at most 80 characters |
| `subject` | text, at most 120 characters: the skill argument the deck teaches |
| `summary` | text, at most 240 characters; shown in the deck list |
| `entities` | 1 to 500 entities, in curriculum order |
| `entities[].id` | kebab-case as above, at most 48 characters, unique in the deck |
| `entities[].kind` | one of the kinds below |
| `entities[].name` | text, at most 80 characters: the card's question |
| `entities[].text` | text, at most 280 characters: the card's answer |
| `relations` | at most 2000 relations |
| `relations[].from`, `.to` | ids of two different entities of this deck |
| `relations[].verb` | one of the verbs below |
| `relations[].text` | text, at most 240 characters: why the relation holds |
| `path`, `anchor` | evidence, on every entity and relation (below) |

The same `(from, verb, to)` may appear once. In `text`, backticks mark code: the card shows the enclosed text in a monospace font.

## Kinds

| Kind | What counts | Example (work queue deck) |
| --- | --- | --- |
| `module` | a package, library or component | `pkg/workqueue (Go)` |
| `object` | a thing with identity and state at run time | `Work`, `Claim`, `Pool` |
| `struct` | a record shape, type or schema | `QueueCommit`, `WorkDefinition` |
| `enum` | a closed set of values | `Work states`, `Request kinds` |
| `error` | an error code or failure the code raises | `request_reused` |
| `invariant` | a rule that must always hold | `Causal tip`, `No clocks` |
| `constant` | a fixed limit or value | `CASAttempts`, `PayloadBytes` |
| `directory` | a directory the code lives in or uses | `pkg/workqueue/` |
| `file` | a file the code reads or writes | `work-queue.jsonl` |
| `concept` | an idea the docs name | `Replay`, `Event sourcing` |

## Verbs

A relation reads `from` verb `to`. The card asks "`<from name>` `<card wording>` …?" and lists every `to` for that verb.

| Verb | Card wording | Meaning | Example (work queue deck) |
| --- | --- | --- | --- |
| `has-a` | has a | holds exactly one of | QueueCommit has a Request |
| `has-many` | has many | contains many of | Projection has many Work |
| `is-like` | is like | an honest analogy; the text says where it stops | Replay is like Event sourcing |
| `implements` | implements | provides the behaviour or protocol of | pkg/workqueue (Go) implements Replay |
| `extends` | extends | builds on and adds to | WorkState extends WorkDefinition |
| `indexed-by` | is indexed by | is looked up by | Work is indexed by Work identity |
| `part-of` | is part of | is contained in | work-queue.jsonl is part of the work-queue branch |
| `requires` | requires | needs, as a precondition or limit | Claim requires Only available Work is claimed |
| `guarantees` | guarantees | ensures, as a postcondition or the error a broken rule produces | Fresh request ID guarantees request_reused |
| `has-type` | has type | its value or schema is | Request has type Request kinds |

Direction matters: `part-of` points from the part to the whole, `has-many` from the whole to the parts. Use one direction for a fact, not both, unless each side teaches something different.

## Evidence

- `path`: repository-relative, `/` separators; no leading or trailing `/`, no `.` or `..` segment, no `\`. It must exist (`check.mjs`).
- `anchor`: an exact substring of one line of the file at `path`, at most 160 characters. Required when `path` is a file; not allowed when `path` is a directory.
- Prefer a declaration line (`type QueueCommit struct {`, `const KINDS = [`) or a sentence of a specification. Avoid alignment whitespace and line numbers: both drift.
- After a source changes, `node <skill-dir>/check.mjs <id>` reports each anchor that no longer matches; open the file, find where the fact now lives, and update `anchor`, `path` or the card text.

## Cards

`TeacherDeck.cards(def)` derives the cards; nothing is stored in the deck file.

1. For each entity, in `entities` order: an entity card with id `<entity id>`. Front: kind and name. Back: `text` and the evidence.
2. Right after it, for each verb in the order of the Verbs table that the entity uses as `from`: a relation card with id `<entity id>.<verb>`. Front: "`<name>` `<card wording>` …?" and the number of answers. Back: every target, in authored order, with its kind, the relation `text` and its `path`.

Order `entities` as a curriculum (`inventory.md`): relation cards follow their `from` entity, so an entity's relations are asked right after it is introduced.

## Links

The app URL fragment is `#<deck id>/<card id>`, for example `#workqueue/projection.has-many`. `#<deck id>` opens the deck at the first card not yet known. The fragment follows the current card, so a copied URL opens the same card.
