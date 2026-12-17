---
name: "Code Health: State ownership"
description: Find hidden multi-phase handoffs, competing writers, and mutable state with mixed or unclear lifetimes.
intent: Make it obvious who owns mutable state, when it may change, and when it stops being valid so reordering, reuse, and refactoring stay safe.
on:
  schedule:
    - cron: "17 12 * * 1-5"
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
      check: State ownership
---

# State Ownership & Lifetimes

**Core question:** *Who owns this mutable value, which phases are allowed to mutate it, and when does it stop being valid?*

Mutable state stays safe when it has **one clear owner** and **one clear lifetime**. Trouble begins when stages quietly hand off values through shared mutable fields or stash short-lived per-request scratch state on a long-lived service. Distinct from **Contracts** (active runtime bugs), a hidden ordering requirement or mixed lifetime is a real structural risk even if today's call order happens to work — do not claim an active bug without tracing a reachable path to it.

## Examples

1. **Hidden multi-phase handoff:** Step 1 mutates `ctx.resolved_discount` or `order.needs_review = true` as a side effect, and Step 3 silently assumes it was already set — nothing in the signatures expresses the ordering, and unit tests for Step 3 must manually pre-populate the field. *Fix:* pass the value explicitly or compute it in one dedicated pass.
2. **Per-operation scratch state on a long-lived object:** A long-lived Python worker or Go exporter keeps `self.current_job_id` or `warnings` on the service instance and relies on `reset()` between runs — leaking state across jobs and blocking concurrency. *Fix:* allocate a per-run context created on entry and discarded on exit.
3. **Post-load mutation of shared config or mutable defaults:** A loaded configuration object is shared across subsystems as if immutable, yet one downstream handler mutates nested maps in place (or a Python function uses a mutable default argument `def process(item, seen=set())`), causing call-order-dependent behavior. *Fix:* resolve once at load time or return a derived copy.
4. **Competing writers to shared caches or module globals:** Multiple unrelated modules insert, mutate, and delete entries in the same singleton map or global registry with conflicting cleanup or locking assumptions. *Fix:* centralize writes behind one owning service.

## What to Verify

1. Trace **one real instance** end to end: creation, every phase/module that writes to it, every reader, and whether it is reused across calls.
2. Check whether mutable fields share one lifetime and whether callers or tests must recreate hidden preconditions in a magic order.
3. Name the single owner (or explicit handoff / per-run context) and a bounded first PR plus a test verifying ordering independence or clean reuse.

## Not a Finding (Mark `clean`)

- **Local mutable accumulators** created, populated, and returned inside one function with no escaping alias.
- **Intentional builders** with a clear construction phase and explicit freeze/build handoff.
- **Well-encapsulated state machines** whose explicit purpose is managing transitions through a validated method surface.
- **Coincidental field names** across unrelated types.
