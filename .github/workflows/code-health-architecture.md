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

Briefly map each starting file to the decision or operation it participates in. Search for its owner, real consumers and parallel implementations. Prefer a shared dependency, repeated decision or handoff across phases over an isolated utility. Compare the starts before pursuing the strongest lead; do not stop at the first bug or force unrelated samples into one story.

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

Require **all** of the following before proposing anything:

1. **Ordinary task.** Ground a realistic next change, test or reuse in an existing feature or variant. Trace the work a maintainer must do today, not just a possible failure.
2. **Unnecessary cost.** Similarity alone is not evidence. For parallel paths, show who still uses each and what ordinary change forces edits to both. Otherwise show a concrete obstacle, such as a local test requiring an unrelated service. Cite callers, code and tests. Check for deliberate differences, compatibility constraints and existing solutions.
3. **Lasting improvement.** Assume the narrow bug is patched. Identify the remaining burden, who should own the decision, and the smallest behavior-preserving change. Name the work that disappears and an observable check that the change stays local.

One bad storage key is a bug. If three independent clients build keys, a format change forces three edits. Lookup by identity could keep the change in the storage owner and its tests. Reject cosmetic cleanup, size alone, speculative frameworks and similar code serving different policies.

## Preview only

Use the shared completion protocol. `create_issue` only stages a preview. Never publish.

Architecture explicitly allows a flagged preview only if searches succeed, filtering alone leaves duplicate status uncertain and the finding meets all criteria with no known duplicate or rejection. In that case follow **One verified issue**, prefix the title with `[Duplicate status unknown]` and explain the gap in **Summary**.

Name the primary lens in the title and use the ordinary task as the before/after scenario. Report one root cause. For `noop`, name the starting lens if used and why the evidence fell short.
