# Intent Attribution & Agent Governance Implementation Notes

This companion records implementation status, safeguards, operational sync
guidance, and the runtime enforcement map for the
[Intent Attribution & Agent Governance Specification](intent-attribution-agent-governance.md).
Normative attribution and policy requirements remain in the main specification.

## Current implementation

The existing implementation provides the initial attribution and reporting foundation:

1. A shared GitHub utility loads `.github/objective-mapping.json`
2. Labels are mapped to numeric weights through `ObjectiveMapping`
3. CLI outcome reports include:

   * `objective_value`
   * `objective_labels`
   * `traced_root_url`
4. Pull request outcomes trace to closing issues before labels are evaluated
5. Direct issue labels are used as a fallback
6. Outcome summaries aggregate attempted and accepted weights
7. Per-label breakdowns aggregate accepted, rejected, and pending outcomes
8. `PolicyCompiler` output shape is defined by `pkg/intent/policy.go` (`ExecutionPolicy`, `PolicyRule`, `PolicyCompiler`) and runtime gate wiring by `pkg/intent/governance.go`

These capabilities remain supported.

In the main specification, they are treated as an early implementation of **intent attribution**, not as proof of business impact.

### Safeguards

The normative safeguards remain in the main specification's
[Safeguards section](intent-attribution-agent-governance.md#safeguards).

### Sync Notes

Until repositories migrate fully to `.github/intent-policy.json`, `.github/objective-mapping.json`
remains the authoritative label-to-intent source for attribution fallback and drift detection.
Here, `.github/intent-policy.json` is an illustrative future path and is not currently checked in.
This specification defines the precedence and sync expectations for that migration, but does
not assign a mandatory repository-by-repository completion deadline.
For this document, "fully migrate" means all active intent keys and governance rules are
defined in `.github/intent-policy.json`, and runtime authorization no longer depends on
reading `.github/objective-mapping.json` except for explicit backward-compatibility paths.

Implementations SHOULD detect drift by comparing the active repository governance inputs —
the compiled rule set from `.github/intent-policy.json` when present, otherwise the effective
label-to-intent selectors derived from `.github/objective-mapping.json` — during validation
or CI. Keys present in one source but not the other SHOULD surface as a sync warning or
compliance failure so attribution and authorization stay aligned.

**Escalation norm**: A sync warning that persists across **3 or more consecutive CI runs**
without a corresponding corrective PR or explicit waiver **MUST** be escalated to a compliance
failure. When a sync warning escalates, the CI check responsible for drift detection **MUST**
fail with a non-zero exit code and open (or update) a tracking issue recording the affected
keys, the first-detected date, and the on-call maintainer as the default assignee. This norm
ensures that aspirational migration language does not mask persistent, unaddressed
configuration drift.

**Status (2026-11-29)**: The escalation norm is **planned, not implemented or verified** in this
repository. **Owner:** Intent Attribution maintainers.

### Operations

**Owner:** Intent Attribution maintainers.

**Deferred implementation:** The CI check in
`.github/workflows/intent-attribution-drift.yml` that invokes a `pkg/intent` drift comparison,
tracks consecutive warnings by affected key, fails on the third consecutive run, and opens or
updates the tracking issue with affected keys, first-detected date, and the on-call maintainer
as assignee is deferred. **Owner:** Intent Attribution maintainers. Until that check exists and
is verified, the escalation norm is not enforced. The workflow file does not currently exist.
The planned trigger is a scheduled CI run on the default branch, so persistent drift can be
detected without a policy change. The check is expected to emit sync warnings and, upon
escalation, a failing check and the tracking issue described above.

## Governance implementation checklist

Status snapshot checked on **2026-12-23**. This date records verification, not
a delivery commitment. The target milestone for orchestrator wiring is the
specification's [Phase 6: broader governance and execution evidence](intent-attribution-agent-governance.md#phase-6-broader-governance-and-execution-evidence).
No approved calendar target is recorded in this implementation note; target
dates below remain unassigned.

| Work item | Status as of 2026-12-23 | Target or milestone |
|---|---|---|
| Orchestrator wiring for `Authorizer.AuthorizeTool` | [ ] Deferred. The method is implemented in `pkg/intent`, but no Go orchestrator call path enforces it; compiled policy remains advisory. | Proposed target—not an existing file or call path: the orchestrator's restricted-runtime tool-dispatch boundary, invoking `AuthorizeTool` immediately before each tool invocation, as described in the [Enforcement section](intent-attribution-agent-governance.md#enforcement). Milestone: Phase 6, after validating the policy model, enforcement boundary, and feature-flag behavior, and before claiming the initial governance release gates are met. Target date: unassigned. |
| Three-consecutive-CI-run escalation norm | [ ] The norm remains specified, but CI enforcement is not implemented or verified. | The norm remains in force; enforcement target date is unassigned. |
| `.github/workflows/intent-attribution-drift.yml` | [ ] Not present. The planned scheduled default-branch drift check and tracking-issue behavior are not implemented or verified. | No delivery milestone or target date is assigned. |
| `.github/intent-policy.json` | [ ] Not present; it remains an illustrative future migration path. `.github/objective-mapping.json` is the checked-in attribution source. | No migration milestone or target date is assigned; do not treat the future policy file as active configuration. |

## Runtime enforcement map

### `Authorizer.AuthorizeTool` Implementation Audit

`Authorizer.AuthorizeTool` and `ResolveRisk` are implemented in `pkg/intent` (see `pkg/intent/governance.go`), but neither is yet called by the Go orchestrator. The following table documents which fields of `ExecutionPolicy` are wired to runtime enforcement and which remain unused.

| `ExecutionPolicy` field | Wired to enforcement? | Notes |
|---|---|---|
| `AllowedTools` | **Implemented, not wired into orchestrator** | `pkg/intent` implements `PolicyCompiler.Compile()`, `mergePolicy()`, and `Authorizer.AuthorizeTool()` for this field, but no orchestrator calls `AuthorizeTool` at tool-call time yet. |
| `DeniedTools` | **Implemented, not wired into orchestrator** | Same as `AllowedTools` — `Authorizer.AuthorizeTool()` checks this field, but it is not yet invoked from the execution path. |
| `Autonomy` | **Not wired** | The autonomy level is compiled into the policy but not checked against actual workflow capabilities at execution time. |
| `WriteScope` | **Not wired** | Defined in the policy model; no runtime enforcement in the Go orchestrator. |
| `HumanApprovalRequired` | **Not wired** | Defined in policy model; human approval gates are not currently tied to `ExecutionPolicy`. |
| `AutoMergeAllowed` | **Not wired** | Not enforced by the orchestrator. |
| `RequiredChecks` | **Not wired** | Not checked before workflow execution. |
| `MaxAttempts` | **Not wired** | Not enforced at the orchestrator level. |
| `RuleIDs` | **Provenance only** | Recorded in the policy for auditing; not used to gate execution. |

**Risk**: Policy constraints defined in `.github/intent-policy.json` (or the equivalent `rules` array) have no runtime effect until the orchestrator calls `Authorizer.AuthorizeTool` and enforces `WriteScope`, `HumanApprovalRequired`, and `RequiredChecks`. Any policy compiled by `PolicyCompiler.Compile()` today is purely advisory.

**Status (2026-11-29)**: Orchestrator wiring for `Authorizer.AuthorizeTool` is **deferred**; no
feature-flagged call path is implemented. **Owner:** Intent Attribution maintainers. Until the
policy model, enforcement boundary, and feature-flag behavior are validated, `ExecutionPolicy`
remains advisory and the risk described above remains.
