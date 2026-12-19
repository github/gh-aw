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

# Architecture: prove the cost of change

**If every current bug were fixed, what would still make an ordinary change, test or reuse unnecessarily hard?** Look for a responsibility in the wrong place, not a file that looks untidy. A small fix can have broad value.

## Find one responsibility

The first sampled file is random. The second, when one is available, repeatedly changed with a file in another directory. Before choosing a lead, run this once for each starting file (also for a manual target):

```bash
node .github/workflows/shared/code-health-explore.cjs focus ${{ github.run_number }} '<repo-relative-path>'
```

`changedTogether` lists up to three source files that changed with this one in at least two recent non-bulk commits, other directories first. `changes` lists the two most recent of those commits for each partner, with their ID, date, subject and touched paths. Co-edits are leads, not proof: read the current code to see why each change had to touch each place. Without history, use current callers and tests.

Map each start to a responsibility, owner, consumers and parallel implementations. Prefer responsibilities that cross owners or phases over isolated utilities, and prefer the start with stronger evidence. Follow the strongest lead without stopping at the first bug or forcing unrelated samples together.

Use `startingLens` to frame the first investigation, **not** as a quota or a five-pass checklist. Follow evidence into another lens if it better explains the cost.

| Starting lens | Follow this relationship |
|---|---|
| Encapsulation | From an owner to independent callers. Which private representation or invariant do they have to reconstruct? |
| Cohesion | Group behavior by callers and reasons to change. Which unrelated responsibilities must be changed or tested together, or which single responsibility is scattered? |
| Coupling | Compare what a consumer uses with everything it must import, construct or mock. Which dependency could actually be avoided? |
| State ownership | Trace one value from creation through writers, readers, retries and reuse. Who must know a hidden ordering or reset rule? |
| Abstraction | Compare independent implementations of one decision, or callers forced through one interface despite distinct needs. Which rules must evolve together and which must not? |

## Show the cost

Cite one of these by commit ID or by test or caller name. If `changes` lists commits that had to edit code outside the responsibility's owner, cite them too, even when you also cite a current dependency:

- **A past change:** a commit that had to edit code outside the responsibility's owner, plus a second commit or later fix that paid the same cost.
- **A current dependency:** a named test, caller or reuse site that must construct, import or mock something it never uses.

Several copies of a rule, a future change that would require several edits, or one current bug are not enough on their own. Report a current bug only if a cost you can cite remains after fixing it.

For example, "two recent format changes each also had to edit three clients that rebuild the same storage key" is evidence. "Five handlers repeat the same check, so a future rule change would need five edits" is not.

## Try to disprove the finding

1. **Challenge it.** Name the tests, parity checks or deliberate separations that already contain the cost, and explain why the cost remains. Check compatibility constraints and existing solutions.
2. **Replay it.** Replay the cited change or test under one small proposed design. Which edits or dependencies disappear, which differences must remain, and what check keeps future changes local? Before suggesting shared logic, show one case where the paths differ and how to preserve that difference.

If the only benefit is fewer copies, do not file. Reject cosmetic cleanup, size alone, speculative frameworks and similar code serving different policies.

## Publish at most one verified finding

Follow the shared protocol. Name the demonstrated flaw (not necessarily the starting lens) in the title. Use the cited change or test as the before/after scenario. Under **Scope & evidence**, list every supporting commit ID from `changes` with what it had to change, then any test or caller names. Report one root cause. For `noop`, name the starting lens if used and why the evidence fell short.
