---
name: "Code Health: Cohesion"
description: Find types or modules mixing unrelated responsibilities that change for different reasons, or one cohesive responsibility fragmented across scattered files.
intent: Keep code that changes for the same reason together and separate unrelated responsibilities so changes and tests stay focused.
on:
  schedule:
    - cron: "17 8 * * 1-5"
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
      check: Cohesion
---

# Cohesion & Separation of Concerns

**Core question:** *Which responsibilities belong together because they change for the same reason — and where are unrelated responsibilities tangled together or one cohesive responsibility artificially scattered?*

Cohesion is about **axes of change**: code sharing invariants and reasons to change belongs together; code changing for independent reasons belongs apart. Distinct from **Abstraction** (whether domain concepts and distinctions are modeled faithfully) and **Coupling** (dependency edges between modules), cohesion asks what belongs *inside* a module or type.

## Examples

1. **Disjoint clusters ("God class/struct"):** An `Invoice` class in Java or C# holds fields where one method cluster only computes tax/totals and another only manages PDF layout and margins, serving unrelated callers and forcing tax tests to build rendering fixtures. *Fix:* extract the rendering concern into its own cohesive type.
2. **Mixing domain policy with transport or UI mechanics:** A Python or TypeScript service interleaves pure eligibility rules with HTTP retries, pagination, and terminal formatting — making core rules untestable without mocking network and stdout. *Fix:* separate pure policy evaluation from I/O orchestration.
3. **Grab-bag `utils`/`helpers` module:** One file accumulates unrelated functions (date parsing, auth header signing, retry backoff, CSV escaping) with no shared data, invariants, or callers, becoming a dependency magnet. *Fix:* move helpers next to the domains that own them.
4. **Shotgun-surgery fragmentation:** One cohesive operation (validating and defaulting a single feature's settings) is split across 6 tiny pass-through files that git history shows must be edited in lockstep for every minor option. *Fix:* coalesce the tightly linked logic into one clear home.

## What to Verify

1. Cluster the methods by fields touched, exported symbols by caller group, or recent commits by the requirement that prompted them — checking whether clusters actually share an invariant that must update atomically.
2. Verify **concrete friction today**: tests forced to set up unrelated dependencies, unrelated caller groups sharing one bloated module, colliding unrelated changes, or lockstep edits across scattered micro-files.
3. Name what stays together, what separates (or merges), and a small behavior-preserving first PR.

## Not a Finding (Mark `clean`)

- **Large declarative schemas, ASTs, or API/config models** whose fields genuinely describe one data structure.
- **Composition roots, routers, and facades** whose job is assembling subsystems.
- **Coordinated transactions or state machines** where fields must update together under one invariant.
- **File length or field count alone** without demonstrated interfering change axes or test friction.
