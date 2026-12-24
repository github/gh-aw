# ADR-92578: Build Pre-Activation and Credit Limit Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92578, issue #92569, ADR-92511 (build activation steps as data), ADR-92513 (build drive memory and ledger steps as data)

## Context

The pre-activation job decides whether a workflow may run. It checks skip conditions, roles, membership, rate limits, run stacks, and issue status. The daily AI credit guardrail, which runs in the activation path, also builds steps for the repo-memory clone, scan-observation restore, and guardrail check.

Before this PR, these steps were built as YAML text in `[]string` values. Each feature wrote its own indentation, quoting, and field order. Quoting errors and misordered steps were only caught when the lock file was produced. The linters in `pkg/linters/stepyaml` and `pkg/linters/broadparam` kept per-function exception lists for this code.

Issue #92569 requires named fields, job-controlled ordering, and byte-for-byte unchanged lock files.

## Decision

Build the pre-activation check steps and the daily AI credit guardrail steps as typed `actions.Step` values from named fields.

- Each feature returns its steps. The pre-activation job orders access and skip checks, while the activation job places the daily credit guardrail.
- Values such as the workflow name, labels, and the max-credit limit are set as environment values through typed literals or context expressions. They are not spliced into YAML text.
- User-authored pre-activation steps pass through `authoredStep`. The lint allowlist in `pkg/linters/stepyaml/stepyaml.go` permits only that bridge and the two pre-activation owners.
- Remove the old string builders and their corresponding step and parameter exceptions.
- Out of scope: the activation job itself and any change to when a workflow runs or who may start it (per issue #92569).

Decision evidence: `compiler_pre_activation_job.go`, `compiler_activation_daily_aic.go`, `feature_skip_conditions.go`, `feature_trigger_access.go`, `feature_run_gating.go`, `issue_status_filter.go`, and the linter files named above.

## Alternatives Considered

1. **Keep the YAML string builders and add more lint exceptions.** This is the state before the PR. Each new feature would add another exception entry, and quoting bugs would still surface only in the generated lock file.
2. **Convert the whole activation job in one change.** This would cover more code in one review. Issue #92569 excludes it, and ADR-92511 already covers activation steps, so this PR keeps its scope to pre-activation and daily AI credit steps.
3. **Keep user-authored steps as raw text (`LegacyText`).** Instead, retain the mapping and index its ID while preserving the existing authored renderer.

## Consequences

### Positive

- Quoting and indentation come from the step renderer, not from each feature. Values that contain quotes or newlines remain single environment values.
- Each job controls step order. Each feature can be tested in isolation.
- `resolveDailyAICToken` now takes its app config and fallback token as arguments and no longer needs the compilation receiver.

### Negative

- `authoredStep` and the new owner allowances in `stepyaml.go` add an exception surface. The surface is narrower than before but still exists.
- Typed steps can still change ordering or script formatting. Compare generated locks and run focused tests to catch drift.

Reviewed by the PR author.
