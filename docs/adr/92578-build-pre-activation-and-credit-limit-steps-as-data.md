# ADR-92578: Build Pre-Activation and Credit Limit Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92578, issue #92569, ADR-92511 (build activation steps as data), ADR-92513 (build drive memory and ledger steps as data)

## Context

The pre-activation job decides whether a workflow may run. It checks skip conditions, roles, membership, rate limits, run stacks, and issue status. The daily AI credit guardrail, which runs in the activation path, also builds steps for the repo-memory clone, scan-observation restore, and guardrail check.

Before this PR, these steps were built as YAML text in `[]string` values. Each feature wrote its own indentation, quoting, and field order. Quoting errors and misordered steps were only caught when the lock file was produced. The linters in `pkg/linters/stepyaml` and `pkg/linters/broadparam` kept per-function exception lists for this code.

Issue #92569 asks for these steps to be built from named fields. Each optional feature should return its own steps, and the job alone should decide their order. The issue states that lock files must stay byte-for-byte unchanged. I have not verified that claim in this gate.

## Decision

Build the pre-activation check steps and the daily AI credit guardrail steps as typed `actions.Step` values from named fields.

- Each feature returns its steps. Examples are `skipConditionSteps`, `membershipCheck`, `rateLimitCheck`, `stackGateStep`, `issueStatusFilterStep`, and `dailyAICGuardrailSteps`. `newPreActivationJob` places them in order.
- Values such as the workflow name, labels, and the max-credit limit are set as environment values through typed literals or context expressions. They are not spliced into YAML text.
- User-authored pre-activation steps pass through `authoredStep`. The lint allowlist in `pkg/linters/stepyaml/stepyaml.go` permits only that bridge and the two pre-activation owners.
- The old string builders and their exception entries are removed from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`. This PR removes 34 exception lines.
- Out of scope: the activation job itself and any change to when a workflow runs or who may start it (per issue #92569).

Decision evidence: `compiler_pre_activation_job.go`, `compiler_activation_daily_aic.go`, `feature_skip_conditions.go`, `feature_trigger_access.go`, `feature_run_gating.go`, `issue_status_filter.go`, and the linter files named above.

## Alternatives Considered

1. **Keep the YAML string builders and add more lint exceptions.** This is the state before the PR. Each new feature would add another exception entry, and quoting bugs would still surface only in the generated lock file.
2. **Convert the whole activation job in one change.** This would cover more code in one review. Issue #92569 excludes it, and ADR-92511 already covers activation steps, so this PR keeps its scope to pre-activation and daily AI credit steps.
3. **Keep user-authored steps as raw text (`LegacyText`) and build only generated steps as data.** This is partly the chosen approach, since `authoredStep` is a bridge. It is not used for generated steps.

## Consequences

### Positive

- Quoting and indentation come from the step renderer, not from each feature. Values that contain quotes or newlines remain single environment values.
- Step order is set in one place (`newPreActivationJob`). Each feature can be tested in isolation.
- `resolveDailyAICToken` now takes its app config and fallback token as arguments and no longer needs the compilation receiver.

### Negative

- The diff touches 31 files, so review is broader than the behavior change.
- `authoredStep` and the new owner allowances in `stepyaml.go` add an exception surface. The surface is narrower than before but still exists.
- Changes to skip, permission, and membership ordering could drift even though the lock files are meant to stay identical. The test coverage added in `TestPreActivationSkipValuesAndOrder` and the existing skip-condition tests must confirm this. The gate has not run them.
