# Inventory: finding entities and relations

How to mine one part of a codebase for a deck. Read before you write: every entity and relation needs evidence you opened in this session (`deck-format.md`, Evidence).

## Reading order

1. The README and any specification or reference page for the subject. They name the concepts, the rules (MUST, MUST NOT) and the limits, usually with the code's own words.
2. Types: struct and record declarations, schemas, enums and constants.
3. Behaviour: validation, state transitions, error constructors, the functions the README names.

Read large files by range or search them for declarations. Note each candidate with its path and the exact line you would anchor on.

## Entities by kind

| Kind | Where to find it |
| --- | --- |
| `module` | packages, libraries, directories with a README, the implementations the docs compare |
| `struct` | `type X struct`, classes used as records, JSON or YAML schemas, record shapes in a specification |
| `object` | things with identity and state at run time: a job, a lease, a branch, a pool |
| `enum` | closed string sets, const blocks, state lists, `switch` statements over a fixed set |
| `error` | error constructors and codes (`queueError("request_reused"`, error classes, exit codes) |
| `invariant` | MUST statements, validation branches that reject, replay or consistency rules |
| `constant` | limits and fixed values (`MaxPendingWork = 4096`), defaults with their meaning |
| `directory`, `file` | paths the code lives in, reads or writes: a ledger file, a config file, an output folder |
| `concept` | ideas the docs name without a single type: replay, idempotency, fairness |

Name an entity the way the code or docs name it (`QueueCommit`, `request_reused`). Merge duplicates: a JavaScript and a Go copy of one idea is one entity unless the deck teaches the difference.

## Relations by verb

| Verb | Where to find it |
| --- | --- |
| `has-a` | a single field: `Request Request`, a required JSON key |
| `has-many` | slices, arrays, maps, lists of records, files with one record per line |
| `indexed-by` | map keys, lookup tables, the key a store uses |
| `part-of` | containment seen from the part: a file in a directory, a record in a file |
| `has-type` | a field's type or a record's schema: `kind` is one of a closed set |
| `implements` | interfaces, protocol implementations, a module that provides a documented behaviour |
| `extends` | embedding, inheritance, a record derived from another with added fields |
| `requires` | preconditions, validations, limits a thing must respect |
| `guarantees` | postconditions, and the error a broken rule produces |
| `is-like` | an honest analogy to another entity or a well-known idea; say where it stops |

Use a verb only where the code or docs support it. When two verbs fit, pick the one a reader would ask about: "What does a commit require?" teaches more than "What is a commit part of?".

## Targets

- A package-sized subject: 40 to 70 entities. A single file: 10 to 25.
- Every entity takes part in at least one relation.
- Rules come in pairs where the code has both: the invariant (`requires`) and the error that enforces it (`guarantees`).
- Each limit appears as a `constant` and is linked to what it limits.

## Curriculum order

Order `entities` so each card builds on earlier ones: overview (modules, concepts), storage (files, directories, branches), records (structs and enums), lifecycle (objects and their states), rules (invariants), limits (constants), errors. Relation cards follow their `from` entity, so put an entity after the entities its relations point to when you can.
