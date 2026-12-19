# Separate safe-output access decisions from job construction

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90641](https://github.com/github/gh-aw/pull/90641)
- **Issue:** [#90638](https://github.com/github/gh-aw/issues/90638)

## Context

Permission calculation and credential steps inspected the handler catalog separately. A change to how a handler uses a token or App could leave the job and the App with inconsistent grants.

Issue #90638 asks for the same access decisions on every path, without changing authorization policy or generated permissions. Examples from the issue: publishing an issue needs `issues: write`, while staging it needs only read access. A handler that uses its own GitHub App must not enlarge the shared App's grant.

Forces:

- Preserve the existing diagnostics in each mode, including dry-run exceptions for OIDC.
- An explicitly empty grant must stay empty rather than inherit workflow permissions.
- Generated permissions and token-minting step order must not change.
- Credential references, token minting, and job-specific adjustments stay in the compiler. The issue's non-goals exclude them from the rules package.

## Decision

Decide access requirements in `pkg/workflow/safeoutputs` before credentials are supplied:

- `safeoutputs/access.go` defines `Staged`, the grant targets `Job`, `SharedApp`, and `HandlerApp`, and `GrantTarget.Includes(brokered, ownApp, explicitToken)`. `Includes` decides whether a handler's grant applies to a given credential. An explicit token that falls back to `GITHUB_TOKEN` still contributes to the job, but it must not expand the shared App's grant.
- `DispatchToolPermissions`, `DispatchPermissions`, and `ContinuationPermissions` compute grants for dispatch and routed continuations from the target and the credential source.
- The authorization helpers (`EffectiveAuthorization`, `CompatibleAuthorities`, `AuthorizationCoverage`, and `ValidateRequestContinuationAuthorization`) are called from the same package, and the existing error messages are kept.
- `pkg/workflow/safe_outputs_access.go` adapts the private handler catalog. `handlerGrants` yields each handler's key, App, and permissions in minting order. `safeOutputTokenReferences` lists the common token references. Named dispatch tools and custom jobs retain their separate checks.
- The compiler and permission calculation consume these decisions. Permission merging, token-minting steps, and token-step validation keep their existing order.

## Alternatives Considered

1. **Keep separate filters for each consumer.** Rejected because the filters can drift when new credential sources are added.
2. **Move credential minting and token references into the new package as well.** Rejected. The issue excludes minting or passing tokens from the rules package, and the compiler still needs job context to create the steps.
3. **Duplicate the grant rules in a separate CLI catalog.** Rejected. Two copies of the access rules would drift apart, and the issue requires one decision for each path.

## Consequences

Positive:

- Access requirements can be tested for global and per-output staging, explicit tokens, separate Apps, and brokered access without building a job graph (`safeoutputs/access_test.go`, and `TestComputePermissionsForSafeOutputsBrokeredGrant` in `safe_outputs_permissions_test.go`).
- Normal and dry-run compilation share the authorization rules, and explicitly empty grants stay empty.
- Permission calculation and token-step code read the rules from one place, which reduces the number of ad hoc filters.

Negative:

- Catalog-dependent grants still require the adapter in `pkg/workflow`. The independent rules do not replace the catalog or change which settings each caller supplies.

Drafted by the Design Decision Gate and reviewed by the PR author.
