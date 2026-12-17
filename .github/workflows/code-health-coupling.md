---
name: "Code Health: Coupling"
description: Find avoidable dependencies — overly wide inputs, inverted direction, cycles, or ambient globals — that make local changes ripple across unrelated modules.
intent: Keep dependency edges narrow and well-directed so components can change, test, and evolve independently.
on:
  schedule:
    - cron: "17 10 * * 1-5"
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
      check: Coupling
---

# Coupling & Dependency Direction

**Core question:** *Which avoidable dependency makes a local change travel too far, or forces a caller or test to depend on far more than it actually uses?*

Good architecture keeps dependency edges **narrow** (depend only on the value or capability needed) and **well-directed** (core domain logic should not depend on outer delivery layers like HTTP frameworks, CLI parsers, or concrete database clients). Distinct from **Encapsulation** (hiding internals inside a legitimate dependency) and **Cohesion** (what belongs inside one module), coupling examines the *edges between modules*.

## Examples

1. **Oversized concrete parameter ("pass the whole world"):** A Java or TypeScript pricing function takes a full `HttpServletRequest`, `AppContext`, or `DatabaseClient` solely to read `currency` — forcing every unit test to construct heavyweight mocks. *Fix:* accept just `currency` or a narrow interface.
2. **Inverted dependency direction:** Core order or scheduling logic directly imports CLI argument structs, web framework request objects, or UI formatting helpers — preventing reuse from background jobs or library callers without faking the outer runtime. *Fix:* translate outer inputs into plain domain values at the boundary.
3. **Ambient environment or singleton coupling:** Deep utility functions read `os.environ`, `System.getenv`, `process.env`, `std::env::var`, or global singletons directly instead of taking inputs — forcing tests to mutate process-wide state and hiding required inputs from signatures. *Fix:* inject the value from the entrypoint.
4. **Mutual cycles or leaked third-party types:** Two packages depend mutually on each other (or pass untyped callbacks to dodge an import cycle), or raw vendor SDK types are threaded five layers deep instead of being mapped once at the edge.

## What to Verify

1. Compare what the consumer actually uses against the full surface it must import, construct, or mock.
2. Check whether direction is inverted, cyclic, or hidden through ambient globals — and verify real cost in current callers, unit tests, or recent cross-directory commits.
3. Name the exact edge to remove, narrow, or reverse, and confirm the simpler boundary does not add speculative indirection.

## Not a Finding (Mark `clean`)

- **Stable, widely used utilities and domain primitives:** High fan-in on a small logger, path helper, or core value type is healthy reuse.
- **Entrypoints and composition roots:** Top-level app bootstrappers and CLI wiring are meant to assemble subsystems and read environment variables.
- **Bulk commits** (repo-wide formatting or renames) as supposed evidence of structural ripple.
- **Speculative interfaces** for a single implementation with no concrete decoupling or testability payoff today.
