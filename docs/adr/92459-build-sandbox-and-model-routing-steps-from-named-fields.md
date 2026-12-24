# ADR-92459: Build Sandbox and Model Routing Steps from Named Fields

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92459, issue #92446, ADR-92419 (build shared workflow steps from named fields)

## Context

The compiler still builds sandbox, container, enclave, NVX, and model routing steps as YAML text lines. The PR changes these builders, including `sandboxed_run_step.go`, `docker.go`, `cloud_hypervisor_install.go`, `enclave_diagnostics.go`, `nvx.go`, `model_routing.go`, `model_routing_default.go`, and `model_routing_dynamic.go`. Each builder decides its own indentation and quoting, and the result is checked only when the lock file is written. Several of these builders are listed as exceptions in `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.

These steps set the limits a run works within. A sandboxed run step has network rules, mounted folders, and a memory limit. Issue #92446 asks that these values be fields that a check can read. Behavior is not meant to change: the PR does not change sandbox limits, versions, or routing decisions.

## Decision

Build sandbox, container image, enclave, NVX, and model routing steps as typed `actions.Step` values with named fields. Render them through the shared renderer defined in ADR-92419. Specifically:

- A sandboxed run step keeps its network rules, mounts, and memory limit as typed fields.
- The model selector is written as an environment value, not as text inserted into YAML.
- Each builder takes only the settings and workflow sections it uses. For example, `generateMicroVMRunnerGuard` takes `engineInput`.
- Text-allowlist entries for the replaced builders are removed. No new allowlist entries are added.

Lock files are expected to stay byte-for-byte unchanged. The PR author reports that all 384 workflows compile without file changes and that the same 255 warnings appear in the same order.

## Alternatives Considered

- **Keep text builders and add allowlist entries.** Rejected in ADR-92419 for the same reasons: each new builder adds an exception, and quoting bugs stay in each builder.
- **Convert only sandbox run steps and leave model routing as text.** This gives a smaller diff. The routing steps would keep the quoting risk, and the model selector would still be inserted into YAML text.
- **Convert every remaining legacy text step in one change.** This gives one representation everywhere, but the lock-file diff would be much larger and the work would exceed issue #92446.

## Consequences

**Positive**

- Sandbox limits and routing settings are fields that a check can read, not text inside YAML.
- The model selector is an environment value, so it is no longer interpolated into YAML text.
- Narrower input types show which settings each builder depends on.
- 97 allowlist lines are removed from `exceptions.txt` and `steps.txt`.

**Negative**

- Legacy text fragments and typed steps coexist during the transition, so readers must handle both.
- The change touches 59 files (29 of them tests) and about 1,170 changed lines, which makes review harder.
- Rendered quoting changes in unit-test expectations. For example, `GH_AW_AWF_VERSION: v0.28.1` now renders as `GH_AW_AWF_VERSION: "v0.28.1"`. The PR reports no lock-file changes, but this should be confirmed against the compiled lock files.
- Not inferable from current PR evidence: whether any generated workflow outside the 384 compiled in the author's check would change.

Drafted by the Design Decision Gate from PR evidence. The PR author must review and complete it before merge.
