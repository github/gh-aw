---
name: "Code Health: Architecture"
description: Follow one responsibility across its owners, callers and tests. Preview at most one design change that would remove a demonstrated recurring burden.
intent: Help maintainers make ordinary changes, tests and reuse less costly without unnecessary redesign.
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
model: router/balanced
strict: true
max-turns: 60
timeout-minutes: 25
imports:
  - uses: shared/code-health.md
    with:
      check: Architecture
safe-outputs:
  # Pilot: the Actions summary shows the title. Read agent_output.json in the agent artifact for the full proposal.
  staged: true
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

Map each start to a responsibility, owner, consumers and parallel implementations. Prefer shared dependencies, repeated decisions or cross-phase handoffs over isolated utilities. If there are two starts, compare them. Follow the strongest lead without stopping at the first bug or forcing unrelated samples together.

For the chosen starting file, run this command once (also for manual reviews):

```bash
node .github/workflows/shared/code-health-explore.cjs focus ${{ github.run_number }} '<repo-relative-path>'
```

Use `startingLens` for the first investigation, **not** as a quota or a five-pass checklist. Follow evidence into another lens if it better explains the cost. `changedTogether` suggests up to three source files edited alongside this one at least twice in recent non-bulk changes. Verify their relationship: co-edits alone prove nothing. With no history, use current callers and tests.

| Starting lens | Follow this relationship |
|---|---|
| Encapsulation | From an owner to independent callers. Which private representation or invariant do they have to reconstruct? |
| Cohesion | Group behavior by callers and reasons to change. Which unrelated responsibilities must be changed or tested together, or which single responsibility is scattered? |
| Coupling | Compare what a consumer uses with everything it must import, construct or mock. Which dependency could actually be avoided? |
| State ownership | Trace one value from creation through writers, readers, retries and reuse. Who must know a hidden ordering or reset rule? |
| Abstraction | Compare independent implementations of one decision, or callers forced through one interface despite distinct needs. Which rules must evolve together and which must not? |

## Try to disprove the finding

Require **all three** before proposing a change:

1. **Ordinary task.** Use a supported case, past change or current task to show the extra work an ordinary change, test or reuse would still require. Reject costs that depend on a hypothetical redesign.
2. **Unnecessary cost.** Similarity alone is not evidence. For parallel paths, show who still uses each and what ordinary change forces edits to both. Otherwise show a concrete obstacle, such as a local test requiring an unrelated service. Cite callers, code and tests. Check for deliberate differences, compatibility constraints and existing solutions.
3. **Lasting improvement.** After any bug fix, what burden remains? Name the right owner, the smallest behavior-preserving change, the work it removes and a check that future edits stay local. Before recommending shared logic, show one case where the paths differ and how the fix preserves that difference.

One bad key is a bug. If each format migration forces edits in three independent clients, lookup by identity could keep key construction in storage and retries local. Reject cosmetic cleanup, size alone, speculative frameworks and similar code serving different policies.

## Preview only

Use the shared completion protocol. `create_issue` only stages a preview. Never publish.

Architecture explicitly allows a flagged preview only if searches succeed, filtering alone leaves duplicate status uncertain and the finding meets all criteria with no known duplicate or rejection. In that case follow **One verified issue**, prefix the title with `[Duplicate status unknown]` and explain the gap in **Summary**.

Name the primary lens in the title and use the ordinary task as the before/after scenario. Report one root cause. For `noop`, name the starting lens if used and why the evidence fell short.
