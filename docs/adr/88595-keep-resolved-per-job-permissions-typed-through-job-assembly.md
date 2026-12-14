# Keep resolved per-job permissions typed through job assembly

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88595](https://github.com/github/gh-aw/pull/88595)
- **Issue:** [#88580](https://github.com/github/gh-aw/issues/88580)

## Context

Resolved workflow permissions were serialized to a `permissions:` YAML string early in parsing. Later compiler, validation, OIDC, token-minting, adaptive-routing, and job-building code parsed that string back into a `*Permissions` value, often more than once. Issue #88580 records the consequences:

- Callers compared rendered strings literally against `"permissions: {}"` and rewrote rendered text during default resolution.
- Repeated re-parsing led to a per-compile cache keyed by the raw permissions string (`cachedPermissions`) and a matching `clearPermissionsCache` step.
- Job-level permissions were stored as `Job.Permissions string`, so augmenting one job (for example, adding `id-token: write` for a create-token step or merging `jobs.<builtin>.permissions`) meant parse, mutate, and re-render each time.

The PR's diff changes `WorkflowData.Permissions` and `Job.Permissions` from `string` to `*Permissions`. It removes the string-keyed cache, and it renders YAML once in `renderJobTo`. Constraints from the issue and PR:

- Lock-file output must not change: comment placement, key order, and shorthand forms stay the same.
- An explicitly empty `permissions: {}` block must still block inferred read access.
- The offline compiler comparison and Wasm golden tests must pass, and recompiling the repository must produce zero lock-file changes. The PR reports both checks as passing.
- Authored pass-through blocks (`steps`, `jobs`, `services`) are out of scope.

## Decision

Store resolved workflow permissions and per-job permissions as typed `*Permissions` values for the whole compile. Query and mutate them with typed operations (`Get`, `Set`, `Merge`, `isExplicitEmpty`, `HasCopilotRequestsWrite`, `HasContentsReadAccess`). Render YAML only in `Job` emission (`renderJobTo`), and remove the string-keyed permissions cache and the string comparisons.

Concretely, the PR:

- changes `WorkflowData.Permissions` and `Job.Permissions` to `*Permissions`;
- adds `Job.ensurePermissions()` as the single mutation entry point for per-job grants, so callers such as `ensureBuiltinSetupContentsRead`, `wireCreateTokenJobs`, and built-in augmentation no longer round-trip through YAML;
- replaces `applyBuiltinJobPermissionsAugmentation`'s parse-merge-render sequence with a typed `Merge`;
- removes `cachedPermissions` and `clearPermissionsCache`.

This is preferred because the permission model is a set of typed grants. Re-parsing a rendered string is an implementation detail that leaks into the compiler, and the cache exists only to compensate for it.

## Alternatives Considered

1. **Keep string storage and keep the raw-string cache.** This is the status quo. It keeps the diff small, but it preserves the duplicate parsing, the literal comparisons against `"permissions: {}"`, and the cache-invalidation step that each new call site must remember.
2. **Dual representation: keep the rendered string and add a typed sidecar.** This would let readers migrate gradually. The downside is that two sources of truth can drift, and every writer must update both. It would also keep `Job.Permissions string` as the emitted field.
3. **Typed through job assembly with render-on-emit (chosen).** One representation until emission. It removes the cache and the string checks, but it changes many call sites at once.

## Consequences

**Positive:**

- Permission reads and augmentations no longer re-parse YAML. The string-keyed `cachedPermissions` cache and `clearPermissionsCache` are removed.
- `isExplicitEmpty()` and `hasJobPermissions()` replace fragile comparisons on rendered text, so `permissions: {}` handling is defined in one place.
- Per-job grants are added through one typed entry point (`ensurePermissions`), which makes later additions local to the job that needs them.

**Negative:**

- The change touches roughly 138 files. Most of the test churn is mechanical (`Permissions: "..."` becomes `NewPermissions...()`, and assertions call `RenderToYAML()`), but it makes the review large.
- `Job` gains hidden state (`permissionLayout`), and `ensurePermissions` normalizes `hasAll` and empty permissions to job-level defaults. Reviewers and future authors must understand this state to reason about the rendered output.
- Output stability now depends on `renderToYAML(layout)` matching the old string format exactly. Lock-file recompilation is the only guard against drift, so it must remain part of the required checks.

## Open Items for Author Review

- Confirm the rationale for choosing `ensurePermissions` over returning new `*Permissions` values from each helper.
- Add the linked ADR reference to the PR body once the ADR is finalized (`ADR: [ADR-88595: Keep resolved per-job permissions typed through job assembly](docs/adr/88595-keep-resolved-per-job-permissions-typed-through-job-assembly.md)`).
