---
name: "Code Health: Contracts"
description: Trace a producer and consumer across a real boundary to find demonstrable behavioral bugs where the two sides disagree on a supported input, default, format, or error condition.
intent: Catch real user-facing or downstream behavioral defects where isolated unit tests pass on both sides but the contract between them is broken.
on:
  schedule:
    - cron: "17 3,9,15,21 * * 1-5"
  workflow_dispatch:
    inputs:
      target:
        description: "Optional file path or directory to inspect instead of sampling"
        required: false
        type: string
# Queue both reviews from the shared backlog check through publication.
concurrency:
  group: gh-aw-code-health
  queue: max
permissions:
  contents: read
  copilot-requests: write
model: router/balanced
strict: true
max-turns: 60
timeout-minutes: 25
imports:
  - shared/reporting.md
  - uses: shared/code-health.md
    with:
      check: Contracts
      layer: code-correctness
      cooldown_days: "14"
---

# Behavioral Contracts & Correctness

**Core question:** *For which concrete, reachable, supported input do a producer and consumer (or an implementation and its established promise) disagree and produce the wrong behavior?*

Unlike Architecture (which targets change cost in working code), **Contracts is strictly a behavioral correctness review**. Inspect starting files one at a time and stop at the first verified bug. Look for real bugs across boundaries — return values, config settings, env vars, JSON/YAML payloads, CLI flags, events, or persisted records — where isolated tests pass on both sides while the handoff between them silently breaks. Never file a Contracts issue for messy code, missing tests alone, or ambiguous requirements.

## Examples

1. **Falsy-value / zero-vs-absent bug:** A schema documents `retries: 0` as "disable retries", yet a TypeScript consumer writes `cfg.retries || 3` (instead of `?? 3`) or a Python consumer writes `cfg.get("retries") or 3` — silently overriding explicit `0` with `3`.
2. **Cross-layer or cross-language schema drift:** A backend service writes a JSON field or env var as `max_tokens` (or a comma-separated list), while a frontend or worker reads `maxTokens` (or expects a JSON array) and silently falls back to a default.
3. **Swallowed errors masked as valid defaults:** A Java `catch (Exception e) { return List.of(); }` or Rust `.unwrap_or_default()` on a parse/permission failure turns a broken config or API error into a plausible-looking empty result.
4. **Precedence, normalization, or boundary disagreements:** Validation code applies CLI > env > file precedence or path normalization differently from runtime execution, or a consumer silently truncates paginated results, `null` vs. omitted keys, negative values, or paths containing spaces.

## What to Verify

1. **Authoritative expectation:** Establish expected behavior independently from a schema, doc, CLI help, behavioral test, or authoritative caller — never guesswork.
2. **Reachable end-to-end trace:** Follow one concrete supported input across producer, normalization/validation, and consumer (even across languages or untouched files), confirming upstream checks do not already reject it.
3. **Tests that challenge the finding:** Look for tests that expect the disputed behavior. If found, cite them in **Scope & evidence** and explain what they establish, what they leave untested, and why the observed result still violates the independent expectation. If a tested step is intentional, report only a proven downstream defect. If intent remains unclear, do not file that finding.
4. **Observable wrong effect & regression test:** Include decisive verbatim excerpts from **both** disagreeing sides, state expected vs. actual behavior (labeling static reasoning as static), and give one concrete regression test case that fails today.

## Not a Finding (Mark `clean`)

- **Missing tests alone** when the code behaves correctly.
- **Ambiguous or unspecified edge cases** where neither docs, callers, schemas, nor tests establish the intended behavior.
- **Unreachable inputs** already rejected by an upstream validator or type constraint.
- **Documented degraded-mode fallbacks or compatibility shims** doing what they were designed to do.
- **Pure structural/maintainability complaints** where both sides agree on behavior.
