---
name: "Code Health: Encapsulation"
description: Find internal representations, formats, or invariants that outside callers are forced to know and reproduce instead of letting the owner hide them.
intent: Let maintainers change a representation, storage format, or invariant inside its owner without repairing outside callers.
on:
  schedule:
    - cron: "17 6 * * 1-5"
  workflow_dispatch:
    inputs:
      target:
        description: "Optional file path or directory to inspect instead of sampling"
        required: false
        type: string
permissions:
  contents: read
  issues: read
  pull-requests: read
  copilot-requests: write
engine: copilot
model: router/balanced
strict: true
max-turns: 60
timeout-minutes: 25
imports:
  - uses: shared/code-health.md
    with:
      check: Encapsulation
---

# Encapsulation & Information Hiding

**Core question:** *What internal representation, encoding, or invariant are outside callers forced to know and reproduce that the owner should hide?*

Encapsulation is about **localizing change**, not adding trivial getters/setters: design decisions likely to evolve (storage layouts, key schemes, sentinel encodings, paired invariants) should live behind one boundary so they change in one place. Distinct from **Coupling** (whether a dependency edge is too wide or inverted) and **State ownership** (mutable ownership across lifecycle phases), this check targets *leaked internal knowledge*.

## Examples

1. **Reconstructing internal keys or formats:** A Rust or Go session cache stores entries under `"sess:" + tenant + ":" + user`, and callers assemble that key format manually to invalidate entries — forcing repo-wide edits if key versioning changes. *Fix:* expose `invalidate_user(tenant, user)` on the cache.
2. **Returning live mutable internals:** A Java or TypeScript `Registry` returns its backing `List`/`Map` directly and callers mutate, sort, or delete entries in place — bypassing validation, locking, or index updates. *Fix:* expose mutation methods or return a read-only copy.
3. **Decoding sentinel values outside the owner:** A Python or C# service encodes special states inside raw strings/numbers (`""`, `-1`, `"err:..."`, bitflags) and multiple consumers duplicate the same decoding checks. *Fix:* return a structured result or owner-side predicate.
4. **Maintaining paired invariants in callers or parsing error text:** External code updates two correlated fields directly (`job.status = "done"; job.finished_at = now`) or branches on substrings of another module's formatted error message instead of calling a transition method or checking a typed error.

## What to Verify

1. Name the owning module and the exact internal representation or invariant leaking across its boundary.
2. Find at least **2 independent external call sites** (or tests forced to poke internals) relying on that same internal detail.
3. Confirm that one realistic representation change inside the owner would break those callers, and name the narrowest owner-side operation that keeps the change local.

## Not a Finding (Mark `clean`)

- **Deliberate wire formats, schemas, and DTOs:** Public API request/response models, config schemas, and serialization records are meant to expose data fields.
- **Plain read-only access chains:** `cfg.server.tls.certPath` on a config record with no hidden invariant.
- **Trivial getter/setter wrappers** that expose the exact same representation under a different name.
- **Private intra-module helpers** sharing an internal shape inside one small cohesive package with no invariant drift.
