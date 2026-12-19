# Separate safe-output access decisions from job construction

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90641](https://github.com/github/gh-aw/pull/90641)
- **Issue:** [#90638](https://github.com/github/gh-aw/issues/90638)

## Context

Safe-output permissions, authorization requirements, and staged or brokered coverage were derived inside `pkg/workflow` while jobs were being built. The logic lived in `safe_outputs_permissions.go`, `safe_outputs_authorization.go`, `compiler_safe_outputs_steps.go`, `compiler_create_token.go`, and `safe_outputs_step_token_validation.go`. Each location repeated its own filters: `isHandlerStaged`, `TokenBroker`, per-handler `GitHubApp` and `GitHubToken` checks, and `excludePerHandlerApps`. Setup, verification, and compilation therefore had to agree by convention.

Issue #90638 asks for the same access decisions on every path, without changing authorization policy or generated permissions. Examples from the issue: publishing an issue needs `issues: write`, while staging it needs only read access. A handler that uses its own GitHub App must not enlarge the shared App's grant.

Forces:

- Normal and dry-run compilation must reach the same decisions and errors.
- An explicitly empty grant must stay empty rather than inherit workflow permissions.
- Generated permissions and token-minting step order must not change.
- Credential references, token minting, and job-specific adjustments stay in the compiler. The issue's non-goals exclude them from the rules package.

## Decision

Decide access requirements in `pkg/workflow/safeoutputs` before credentials are supplied:

- `safeoutputs/access.go` defines `Staged`, the grant targets `Job`, `SharedApp`, and `HandlerApp`, and `GrantTarget.Includes(brokered, ownApp, explicitToken)`. `Includes` decides whether a handler's grant applies to a given credential. An explicit token that falls back to `GITHUB_TOKEN` still contributes to the job, but it must not expand the shared App's grant.
- `DispatchToolPermissions`, `DispatchPermissions`, and `ContinuationPermissions` compute grants for dispatch and routed continuations from the target and the credential source.
- The authorization helpers (`EffectiveAuthorization`, `CompatibleAuthorities`, `AuthorizationCoverage`, and `ValidateRequestContinuationAuthorization`) are called from the same package, and the existing error messages are kept.
- `pkg/workflow/safe_outputs_access.go` adapts the handler catalog. `handlerGrants` yields each handler's key, App, and permissions in catalog order for a target, and `safeOutputTokenReferences` lists every token expression. Catalog order is also the minting order for per-handler Apps.
- The compiler and permission calculation consume these decisions. Permission merging, token-minting steps, and token-step validation keep their existing order.

## Alternatives Considered

1. **Keep the derivation inside `pkg/workflow`.** Rejected. Setup and verification can only reach the decisions by building jobs, and repeated filters can drift between normal and dry-run compilation.
2. **Move credential minting and token references into the new package as well.** Rejected. The issue excludes minting or passing tokens from the rules package, and the compiler still needs job context to create the steps.
3. **Duplicate the grant rules in a separate CLI catalog.** Rejected. Two copies of the access rules would drift apart, and the issue requires one decision for each path.

## Consequences

Positive:

- Access requirements can be tested for global and per-output staging, explicit tokens, separate Apps, and brokered access without building a job graph (`safeoutputs/access_test.go`, and `TestComputePermissionsForSafeOutputsBrokeredGrant` in `safe_outputs_permissions_test.go`).
- Normal and dry-run compilation share one set of decisions and errors, and explicitly empty grants stay empty.
- Permission calculation and token-step code read the rules from one place, which reduces the number of ad hoc filters.

Negative:

- The `GrantTarget` enum and `Includes` must match the brokered-token rules exactly. A change to one must be made in the other.
- The iterator-based helpers (`handlerGrants`, `safeOutputTokenReferences`) add indirection that reviewers must follow to see the catalog order.
- The change is behavior-preserving but broad. Generated permissions and token-step order depend on existing tests to confirm parity.
