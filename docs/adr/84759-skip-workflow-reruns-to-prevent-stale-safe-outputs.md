# ADR-84759: Skip Unsupported Workflow Reruns Instead of Changing Artifact Selection

**Date**: 2026-12-05
**Status**: Draft
**Deciders**: Not recorded in PR evidence (PR authored by pelikhan)
**Pull Request**: [#84759](https://github.com/github/gh-aw/pull/84759)

---

## Context

After **Re-run failed jobs**, the consumer jobs of a compiled gh-aw workflow (`validate_agent_output`, `safe_outputs`, `conclusion`) can download the first attempt's `agent` and `agent-output-fallback` artifacts instead of the rerun's. Issue [#84094](https://github.com/github/gh-aw/issues/84094) reports a case where attempt 1's agent job recorded `report_incomplete`, attempt 2 succeeded, but validation failed on the stale attempt-1 output and the result was never published.

The root cause is upstream. `actions/download-artifact` v8.0.2 lists artifacts with `latest: true`, and `@actions/artifact` keeps the highest artifact ID per name. Attempt 2's artifacts received lower IDs than attempt 1's, so the stale artifacts win. The issue notes that downloading by `artifact-ids` does not avoid the problem in v8.0.2, because that path filters the already-deduplicated list.

Forces:

- Reruns of failed jobs can reuse successful dependencies from an earlier attempt, so downstream jobs can consume outputs that do not belong to the current run.
- The fix must not depend on an upstream toolkit change that has not landed (actions/download-artifact#491, actions/toolkit#2540).
- Every job that consumes agent output must be covered, including `always()` consumers, custom jobs, and reusable workflow callers, not only the three named in the issue.
- Existing compiled workflows must be recompiled to adopt any compiler change.

## Decision

Compile every job with a guard that requires `github.run_attempt == 1`. Preserve each job's existing condition by wrapping it in the same expression:

```yaml
if: "${{ github.run_attempt == 1 && (always()) }}"
```

- `guardWorkflowReruns` runs after job finalization in `buildJobsAndValidate`, so it covers all jobs in the job manager, including custom jobs and reusable callers.
- Jobs without an existing condition receive `${{ github.run_attempt == 1 && success() }}`, preserving the implicit success gate.
- Compiled jobs are skipped when `github.run_attempt` is greater than `1`. Operators are directed to start a new workflow run instead of re-running jobs.
- Documentation in `common-issues.md` describes the skipped rerun behavior and the need to recompile after upgrading.

## Alternatives Considered

1. **Make the consumers select the current attempt's artifacts.** Have the agent job name its artifacts with `github.run_attempt` and expose the name as a job output, so consumers download the exact artifact. This is the approach the issue suggests. It keeps reruns working, but it requires changes to the artifact contract, to every consumer, and to any external tooling that reads artifact names. Rejected for this change because it widens the blast radius of a compiler fix. It remains a candidate for a future change that supports reruns.
2. **Guard only the known consumers (`validate_agent_output`, `safe_outputs`, `conclusion`).** This is narrower, but it leaves custom jobs and reusable callers that consume agent output unprotected. Rejected because the failure mode would recur through any new consumer.
3. **Keep the status quo and wait for the toolkit fix.** Reruns would continue to produce stale safe outputs with no guardrail. Rejected because the failure silently drops or misvalidates reviews and comments.

## Consequences

Positive:

- Downstream jobs can no longer consume artifacts from an earlier attempt, so stale safe outputs are prevented regardless of upstream artifact-selection behavior.
- The guard applies uniformly to every compiled job through one function, which keeps the rule easy to audit.
- Preserved job conditions keep existing `always()` and `failure()` semantics for attempt 1.

Negative:

- Re-running failed jobs is no longer supported. Operators must start a new run, which is more expensive and may surprise users who relied on reruns.
- Existing workflows keep their old lock files until recompiled, so the guard only applies after recompilation.
- The generated expressions are more complex, and tests that asserted the old `if` strings had to be updated.
- The guard touches every job, so any future compiler change to job conditions must keep the `run_attempt` prefix intact.

---

*Draft generated from PR #84759 evidence and linked issue #84094. Deciders and any context not stated in the PR must be confirmed by the author before merging.*
