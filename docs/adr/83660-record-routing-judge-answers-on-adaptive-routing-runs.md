# ADR-83660: Record Built-in Routing Judge Answers on Adaptive Routing Runs

**Date**: 2026-12-03
**Status**: Accepted
**Deciders**: rabeckett (PR author)

## Context

Adaptive routing learns only from whether each run passed or failed. Issue [#83589](https://github.com/github/gh-aw/issues/83589) names two cases that pass/fail misses:

- A run can pass and still do poor work. On Ponytail Reviewer, one model passed 99% of 264 runs while its judged review quality fell from 99 to 87.
- A run can fail for reasons no model could get past. On 2 December, the Daily Go Test Parallelizer failed for every model because a test on `main` was broken and its race run exceeded Go's 10-minute timeout. A different failure that week, running out of the 60-call cap, was specific to one model.

gh-aw already has a judging mechanism. Evals put YES/NO questions to a cheap judge after a run and record the answers in the unified session. However, evals:

- run only when a workflow declares its own questions;
- run only after the agent job succeeded; and
- show the judge only the agent's output, not the instructions the workflow gave it.

Forces:

- Routing history must stay a pass/fail signal until the answers have been checked against what actually happened.
- A learning workflow should not need to configure anything to get these answers.
- The judge should reuse the workflow's evals model and credential rather than introduce a new one.
- Decisions usage is not yet priced (see [#82243](https://github.com/github/gh-aw/issues/82243)), so judge calls have no reliable cost figure.

## Decision

When a workflow sets `model-routing.learning` to `observe` or `true`, gh-aw asks two built-in judge questions after the agent runs, whether it passed or failed. If the current model identity is unavailable, the judge skips rather than send evidence it cannot anonymize:

- **Quality** (judged on instructions and proposed outputs): did the run do what the instructions asked, correctly and within their rules?
- **Environment** (judged on instructions, error categories, the redacted log tail, and up to 20 recent routing history rows from the same workflow definition, with model names anonymized): was the failure caused by something no model could get past?

The judge runs before the run's pass or fail is decided, so it answers both questions. The routing history keeps only the answer that matches the verdict, together with the run's error categories:

- a quality answer for a pass;
- an environment answer for a failure; and
- neither for a run skipped as a platform failure.

The judge's evidence is not added to the evals artifact or to routing history. Its answers do not change which model runs, whether a run counts, or what a failure issue says. Workflows without learning are unchanged. A workflow's own evals still run as they do today.

## Alternatives Considered

1. **Use the existing evals mechanism with workflow-declared questions.** Rejected. Evals run only when a workflow declares questions, only after the agent succeeded, and the judge sees only the agent's output. Built-in questions need to run on failed runs and need the instructions the agent received.
2. **Act on the answers immediately.** Rejected for this change. The answers have not been checked against actual outcomes, so letting them change routing or failure reporting would act on unverified judgments. This is deferred to a later change.
3. **Record judge evidence in the evals artifact or routing history.** Rejected. Mixing judge evidence into those records would blur the existing pass/fail signal that routing history depends on.

## Consequences

**Positive**

- Routing history can gain a quality signal for runs that pass but do poor work, and an environment signal for failures no model could have passed.
- Answers are recorded in the unified session and surfaced through `gh aw routing status` and the routing step summary, so they can be checked before they affect routing.
- No configuration is needed beyond `model-routing.learning`, and workflows without learning are unchanged.
- The judge reuses the workflow's evals model and credential, so no new credential is introduced.

**Negative**

- Every learning run that reaches the judge makes two Decisions requests. Their cost is not reliably measured while Decisions usage is unpriced, and the credit guard's fallback is an estimate, not a tariff.
- The judge's answers are unverified until they are checked against actual outcomes, so they may be wrong in either direction.
- The judge step is `continue-on-error`, so a judge failure produces a warning and no answer, rather than a failed job.
- The evals job can run when the agent fails. Workflow-defined evals and their state push still require agent success.

*ADR drafted by the Design Decision Gate and reviewed by the PR author.*
