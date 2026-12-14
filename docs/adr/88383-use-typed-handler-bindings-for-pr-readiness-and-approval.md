# Use typed handler bindings for PR readiness and workflow approval

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88383](https://github.com/github/gh-aw/pull/88383)
- **Issue:** [#88378](https://github.com/github/gh-aw/issues/88378)

## Context

Issue #88378 describes built-in safe-output handlers split across two partial registries (one of which looks up fields by string name via reflection) plus six or more hand-maintained functions. Each function repeats every handler field for extraction, `max` validation, tool enablement, runtime config serialization, and prompt guidance. A contributor can update one list, compile cleanly, and leave permissions, advertised tools, or runtime config out of sync without any error.

This PR pilots a fix on two handlers that differ in risk:

- `mark_pull_request_as_ready_for_review`: an ordinary handler that needs `pull-requests: write` when not staged. In staged mode, filters can still require read permissions.
- `approve_workflow_run`: an authorization-sensitive handler. Its permissions depend on the `comment` option, and staged approval grants no permissions. The existing external credential requirement is unchanged.

Constraints from the issue and PR:

- Existing YAML syntax, wire JSON keys, error precedence, and import authorization conflict detection must not change.
- Other handlers and the JavaScript runtime stay as they are for this pilot.
- Recompiling the repository's workflows must produce no lock-file changes. The PR reports this holds.

## Decision

1. **One typed binding per pilot handler.** `pkg/workflow/safe_output_bindings.go` adds `safeOutputBinding`, a set of typed closures for base config access, decoding, setting, merging, config building, tool constraints, and repo-target access. A generic `staticSafeOutput[T]` builds a `safeOutputHandlerDescriptor` from one table row. The two pilot handlers are defined as `markReadyHandler` and `approveRunHandler`. Each row owns its key, tool name, parser, permission builder, constraints, and runtime config builder.
2. **Indexes built at init.** `safe_output_handlers.go` builds `typedSafeOutputHandlers` and `typedSafeOutputFields` in `init()`. It also registers the typed rows' builders in `handlerRegistry` and their constraints in `toolConstraintBuilders`. The legacy `StructField` remains as a metadata key.
3. **Consumers loop over typed rows.** Config extraction uses the typed rows before and after the legacy advisory parsers, preserving both pilot handlers' positions. `max` validation, tool enablement, prompt sections, enabled-state checks, authorization inventory, and repo-target accessors use the typed binding for these two handlers. Other rows keep the reflective path.
4. **Legacy entries removed.** The two handlers are removed from the old partial registries, the hand-written tool-constraint map, the permission switch, and the hand-written `max` and prompt blocks.
5. **Tests pin behavior.** `TestTypedSafeOutputCoverage` checks that each typed row matches its embedded tool schema, YAML key, and config. `TestTypedSafeOutputOrder` pins error precedence. `TestSafeOutputAuthorizationApprovalOverride` keeps import authority conflicts failing. A permissions test covers staged `approve-workflow-run`.

The isolated import authorization decode still runs before templatable fields are mutated. The pilot does not change how imported authorization requirements are retained when a local value takes precedence.

## Alternatives Considered

1. **Keep the status quo.** Add each new handler to every hand-maintained list. This is what the issue reports as the drift risk, so it was rejected.
2. **Migrate all built-in handlers in one change.** This would remove the dual mechanism sooner. The issue explicitly excludes it from this pilot, so each family can be reviewed and tested separately.
3. **Keep reflection-based lookup for the pilot handlers.** This would reuse the existing field-name path. The issue requires no runtime reflection on the production path for migrated entries, so it was rejected.

## Consequences

**Positive**

- A pilot handler's enablement, permissions, config, constraints, `max` validation, and prompt metadata are defined once, in one table row.
- Schema, key, and tool-name drift for migrated rows is caught by `TestTypedSafeOutputCoverage` instead of by inspection.
- Error precedence, staged-approval permission behavior, and import authorization conflicts are covered by tests. The PR reports no lock-file changes.

**Negative**

- Two mechanisms coexist until the remaining families migrate. Consumers must branch on the typed binding or fall back to reflection.
- `init()` mutates shared registries (`handlerRegistry`, `toolConstraintBuilders`). Correct registration now depends on package initialization order, and a future typed row that skips this wiring would fail silently.
- Typed rows retain `StructField` for compatibility with legacy metadata consumers, not for field access.
- The generic `staticSafeOutput[T]` closures are harder to read than the flat literals they replace.

Reviewed by the PR author.
</content>
