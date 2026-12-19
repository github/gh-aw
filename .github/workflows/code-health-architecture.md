---
name: "Code Health: Architecture"
description: Follow one responsibility across its owners, callers and tests. Report at most one design flaw with a demonstrated recurring cost.
intent: Help maintainers make ordinary changes, tests and reuse less costly without unnecessary redesign.
on:
  schedule:
    - cron: "17 0,6,12,18 * * 1-5"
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
  - uses: shared/code-health.md
    with:
      check: Architecture
      starts: co-changed
# The sampler reads up to 500 recent commits; a shallower checkout silently shortens its window.
checkout:
  fetch-depth: 500
safe-outputs:
  report-failure-as-issue: false
  report-failed-jobs: false
  threat-detection:
    report-as-issue: false
  report-missing-tool:
    create-issue: false
  report-missing-data:
    create-issue: false
---

# Architecture: what should be able to change independently?

**Decide whether the sampled code reveals an architectural problem worth addressing.** Trace how a capability works across components. Look for design choices that make it unnecessarily hard to change, extend or reuse one component independently of another.

Publish at most one finding, and only if one of the evidence paths below demonstrates a meaningful cost and you can explain what would become easier to change. **Finding nothing worth reporting is a successful review.** If no lead clears that bar, use `noop` to explain briefly what you checked and why. If blocked, follow the shared `report_incomplete` rule instead.

## Trace a capability

The first sampled file is random. The second, when one is available, repeatedly changed with a file in another directory. Run this once for each starting file before comparing leads (also for a manual target):

```bash
node .github/workflows/shared/code-health-explore.cjs focus ${{ github.run_number }} '<repo-relative-path>'
```

`changedTogether` lists up to three source files that changed with this one in at least two recent non-bulk commits, other directories first. `changes` lists the two most recent of those commits for each partner, with their ID, date, subject and touched paths, not diffs. Co-edits are leads, not proof. Cite a change only when its description and current code or tests establish why both places had to change.

For each start, identify a decision, who owns it and who depends on it. Where does another component have to reconstruct that decision, know private details or coordinate steps in a particular order? Follow promising evidence across boundaries. Judge impact by the work the design forces on others, not by the size of the fix.

Use `startingLens` to frame the first investigation, **not** as a quota or a five-pass checklist. Follow evidence into another lens if it better explains the cost.

| Starting lens | Follow this relationship |
|---|---|
| Encapsulation | From an owner to independent callers. Which private representation or invariant do they have to reconstruct? |
| Cohesion | Group behavior by callers and reasons to change. Which unrelated responsibilities must be changed or tested together, or which single responsibility is scattered? |
| Coupling | Which part of a larger system must a consumer bring along to use one capability? What does that prevent it from doing independently? |
| State ownership | Trace one value from creation through writers, readers, retries and reuse. Who must know a hidden ordering or reset rule? |
| Abstraction | Compare independent implementations of one decision, or callers forced through one interface despite distinct needs. Which rules must evolve together and which must not? |

## Demonstrate the impact

Use a real change, caller or test to show how the design limits independent change. Name the affected components and the work one must do because of a decision in the other. What burden would remain even if every current bug were fixed?

- **Recurring changes:** Show two changes, or a change and a later fix, that forced the same coordination outside the owner.
- **A current dependency:** Trace a named caller or test to an existing constraint on how a component can evolve or be reused. Explain the consequence for the capability itself. Tests can expose that constraint even without commit history.

For example, "three clients build storage keys, so a future change might need three edits" is only a lead. The evidence is that two actual format changes each forced those clients to rebuild keys differently. If storage owned key construction, clients could keep looking up records by identity while the format evolved. A single bug likewise needs evidence of a lasting design cost.

## Try to disprove the finding

1. **Challenge it.** Name the tests, parity checks or deliberate separations that already contain the cost, and explain why the cost remains. Check compatibility constraints and existing solutions.
2. **Replay it.** Walk through the cited change, caller or test under one small proposed design using the current code. Which component could now change independently? Which edits or dependencies disappear, which differences must remain, and what check keeps future changes local? Before suggesting shared logic, show one case where the paths differ and how to preserve that difference.

If the only benefit is fewer copies, do not file. Reject cosmetic cleanup, size alone, speculative frameworks and similar code serving different policies.

## Publish at most one verified finding

Follow the shared protocol. If several findings qualify, choose the one with the greatest demonstrated impact. Report one root cause. Name the design problem in the title and use the real task as the before/after scenario.

Under **Scope & evidence**, name the callers or tests that demonstrate the cost. When `changes` supports the finding, also cite each supporting commit ID and what had to change. Without supporting history, explain how the named caller or test establishes the current constraint.

For `noop`, name the starting lens if used and why the evidence fell short.
