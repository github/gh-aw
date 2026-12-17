---
name: "Code Health: Abstraction"
description: Find missing domain concepts that callers keep reconstructing, or flawed abstractions that force distinct concepts into one tangled interface.
intent: Represent real domain rules once and preserve necessary distinctions so adding a new case does not scatter edits or special-case flags across the codebase.
on:
  schedule:
    - cron: "17 14 * * 1-5"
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
      check: Abstraction
---

# Abstraction & Domain Modeling

**Core question:** *Which domain concept is missing (forcing callers to reconstruct the same rule repeatedly), or which existing abstraction blurs two genuinely distinct concepts together?*

Good abstractions match the real concepts of the domain: they unify one shared rule behind a single owner and preserve distinctions so illegal states or semantic mix-ups are hard to express. Distinct from **Cohesion** (what belongs inside a module), abstraction evaluates whether the *types, vocabulary, and interfaces* faithfully model the domain.

## Examples

1. **Repeated domain decision across callers:** Multiple modules independently evaluate `order.status == "paid" && !order.refunded && order.total > 0` or branch on the same shipping-tier string to compute eligibility — forcing every call site to update when a new tier is added. *Fix:* introduce one authoritative domain predicate or descriptor.
2. **Primitive obsession erasing distinctions:** Bare integers or strings carry incompatible meanings — seconds vs. milliseconds, calendar days vs. 24-hour intervals, raw text vs. escaped SQL/HTML, relative paths vs. URLs — so callers guess conventions or mix units. *Fix:* represent the distinct concepts with clear types or explicit fields.
3. **Boolean-flag / wrong-abstraction overload:** A single function like `sync_records(items, dry_run, force, include_deleted, is_backfill)` forces two different workflows through one tangled branch tree. *Fix:* split into two honest operations sharing only low-level helpers.
4. **Competing representations or leaky interfaces:** Two subsystems model the same entity (such as an account permission or subscription plan) in subtly different shapes needing ad-hoc conversion glue everywhere, or an interface forces half its implementations to throw `NotImplemented` / downcast to concrete types.

## What to Verify

1. Start from **real callers**, not a preferred design pattern: count independent sites reconstructing the same domain rule, parallel models of one entity, or special-case flags forced by an overloaded interface.
2. Distinguish a **truly shared domain rule** (which must evolve together) from two independent policies that merely look similar today.
3. Show one realistic future change (adding a variant, unit, or workflow case) that becomes cleanly simpler with the proposed concept or split.

## Not a Finding (Mark `clean`)

- **Coincidental syntactic similarity** between genuinely independent business policies that should remain free to diverge.
- **One authoritative `switch`/`match` or lookup table** that already owns dispatch in a single place.
- **Speculative frameworks, factories, or interfaces** for a single implementation.
- **Purely cosmetic renames** that change no distinction or call-site burden.
