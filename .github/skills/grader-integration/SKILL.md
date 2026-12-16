---
name: grader-integration
description: Integrate a built-in session grader across JavaScript, Go, tests, specification, and references.
---

# Integrating a Grader

Deliver built-in implementation, registration, tests, spec, and references
together. For configuration-only requests, reuse existing graders.

## Load the contract

- Read [developer](../developer/SKILL.md) for commands/caches and
  [developer-internals](../developer-internals/SKILL.md#session-graders).
- Read the [graders specification](../../../docs/src/content/docs/specs/graders-specification.md)
  and the closest implementation/test pair.
- For operational-value measurement, load
  [operational-value-designer](../operational-value-designer/SKILL.md)
  and its linked run-scoped contract.
  For new event evidence, also read the
  [unified-session specification](../../../docs/src/content/docs/specs/unified-agent-session-specification.md).

## Invariants

- Compute only over the redacted in-memory canonical events
  (`type`, `data`, `provenance`) and data-only configuration. No file, network,
  process, environment, clock, randomness, model calls, or input mutation.
- Reuse `createSessionLookups(session)` from
  `actions/setup/js/grader_session.cjs`; share family analysis once per call.
  No raw-log parsing, checkout reads, or later GitHub facts.
  Preserve phase filters, scoped correlation, and deduplication.
- Distinguish an observed zero/empty population from missing, redacted,
  malformed, conflicting, or incomplete evidence. Missing required evidence
  yields `value: null`, `status: unavailable`, `passed: null`.
  Surface computation failures as errors.
- New analyses are opt-in. Preserve the ten cheap defaults, explicit disables,
  and bounded inputs for expensive algorithms. Do not expand defaults.
- Built-ins run in conclusion after collection/redaction. Workflow-provided
  `graders.<distinct-id>.script` runs only in the separate restricted graders
  job. Never add user code or user steps to conclusion.
  Built-in script overrides and all `run` fields remain invalid.
- Reserved `graders.operational-value.script` returns a nonempty ordered array
  of unique `{id,value}` metrics; the first is primary. Other custom IDs return
  a finite number, null, or a result object, not that array.
  Never rewrite published sessions or historical results.

## 1. Freeze the metric

Specify: stable kebab-case ID, purpose, exact
formula, eligible population/denominator, evidence fields and scope, native
unit, bounds, direction, threshold policy, complexity/input bound, and
zero/missing/malformed rules. Activity is not correctness or value.
Diagnostic-only metrics need no direction/threshold.

Avoid duplicate metrics; freeze synthetic expected values before implementation.
For research-derived metrics, verify and cite primary formulas/sections.
Distinguish matching metrics from related ideas; document gh-aw deviations.
Never invent citations or attribute native formulas/thresholds to papers.

For unrecorded evidence, update event types, schemas, collectors, and fixtures
only if instrumentation is in scope; otherwise report the blocker.

## 2. Implement and register JavaScript

1. Implement in the closest `actions/setup/js/*_evidence_graders.cjs` family,
   `actions/setup/js/trajectory_graders.cjs`, or a small dedicated module.
   Use typed JSDoc and session-derived indexes.
2. Wire the ID through `BUILTIN_GRADERS` in
   `actions/setup/js/trace_graders.cjs`. Use its normalization/threshold/error
   path; preserve schema-v2 identity, value, unit, status, and outcome.
3. Add metadata to `actions/setup/js/builtin_graders.json`;
   `BuiltinGraderRegistry` in `pkg/workflow/graders_config.go` loads it.
   Validate configuration in Go and JavaScript.
   Change `pkg/parser/schemas/main_workflow_schema.json` only for schema changes.
4. For new imports, verify transitive shipping in
   `actions/setup/session_parsers.go` and `graderRuntimeSources` in
   `pkg/cli/graders_run.go`. The evidence-family embed glob does not populate
   replay staging automatically. Prove staged imports work.

## 3. Wire Go and native replay

Go registration is not native computation. Inspect
`pkg/cli/graders_native.go` and dispatch in `pkg/cli/graders_run.go`:
the ten defaults execute natively; others use staged JavaScript.

For requested/existing native support, match JS calculation/evidence rules,
register native dispatch, and
check `nativeGraderSupportsDefinition` in `pkg/cli/graders_regrade.go`.
Do not silently route a configuration to native code that ignores it.
Preserve JavaScript fallback for unsupported definitions.

Extend `pkg/cli/graders_native_parity_test.go`; its oracle selects defaults,
so select opt-in IDs explicitly.
Compare value/null, status, passed, metadata, and implementation identity over
shared fixtures. Add independent expected values to catch shared bugs.
For semantic changes, review implementation identity/version and replay/cache
invalidation; corrections are prospective.

## 4. Test behavior and delivery

- JavaScript family tests and `actions/setup/js/trace_graders.test.cjs`:
  hand-computed normal/zero values, absent and malformed evidence, partial or
  duplicate/scoped observations, config validation, inclusive threshold edges,
  nonfinite results, determinism, input immutability, and forbidden I/O.
- `pkg/workflow/graders_config_test.go`: registry metadata parity, explicit
  opt-in/disable behavior, config validation, and manifest round-trip.
  Preserve `TestBuiltinGraderRegistryMatchesRuntime`.
- `pkg/cli/graders_run_test.go`: replay the explicitly enabled grader from a
  canonical session and exercise staged imports. Extend native parity tests
  for Go computation changes. For replay identity/collection changes, extend
  the relevant `pkg/cli/graders_regrade*_test.go` suites.

Assert result shape and evidence rules, not source text or constants alone.
Preserve default-grading performance checks; test expensive input bounds.

## 5. Update specification and references

Update the [graders specification](../../../docs/src/content/docs/specs/graders-specification.md)
and [Graders reference](../../../docs/src/content/docs/experimental/trace-graders.md)
with the contract and a minimal opt-in declaration. Update the
[evidence catalog](../../../docs/src/content/docs/experimental/grader-catalog.md)
or relevant family reference with formula, evidence, missing-data behavior,
limitations, and verified research links. Keep pinned historical inventories
historical; do not insert newly introduced graders into past revisions.
Add shared workflow fragments only when requested; follow upstream-source rules.

## 6. Verify and hand off

Use developer environment setup. Run `make fmt`, changed family tests, and:

```bash
npm --prefix actions/setup/js run test:js -- trace_graders.test.cjs grader_session.test.cjs
go test ./pkg/workflow -run '^TestBuiltinGraderRegistryMatchesRuntime$' -count=1
go test ./pkg/cli -run 'Test(StageGraderRuntime|NativeBuiltinGradersMatchJavaScript)' -count=1
```

Add the new grader's tests to these selectors. Run `make recompile` after
workflow Markdown changes and the final
`make agent-report-progress` before publishing. Do not dispatch workflows.

Deliver contract, changed integration points, exact checks/results, and limitations.
Stop with a blocker if evidence, parity, packaging, or validation is unverified;
never call a partial integration complete.
