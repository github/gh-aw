# ADR-91394: Accept supported Actions job fields in custom jobs

**Date**: 2026-12-21
**Status**: Draft
**PR**: #91394

## Context

Custom jobs declared under frontmatter `jobs:` rejected supported GitHub Actions job fields. The custom-job schema omitted fields for `container`, `services`, `defaults.run`, `snapshot`, and `cancel-timeout-minutes`, as well as gh-aw's `cache-mode`; the shared permissions schema omitted `artifact-metadata`. Issue #91279 also reports missing service `entrypoint` and `command`.

Built-in jobs (for example `agent`) are augmented by the compiler, so their runtime configuration remains compiler-owned. Lock-file validation expects every service entry to be a mapping, not a string. Container and service inputs remain schema-validated, including unknown-key rejection; untrusted contexts are rejected and the existing credential lint rejects literal registry credentials while allowing secret references.

The bundled Actions language schema defines the requested native fields and service mapping. It does not define gh-aw's `cache-mode`; the existing `ValidateWorkflowWithCacheMode` extension adds that field to emitted-lock validation. This change supports only the listed fields on ordinary custom jobs and does not claim parity for all GitHub Actions job fields.

Forces:

- Users need the supported GitHub Actions job fields and gh-aw's cache policy in ordinary custom jobs.
- The bundled Actions language schema is the source of truth for native container, service, default, snapshot, and cancellation-timeout shapes.
- Workflow-level and job-level permissions share one frontmatter schema and one permission model.
- Compiler-owned built-in jobs must not accept the new custom-job runtime settings.
- The injected GH_HOST step must run in minimal container images that provide POSIX `sh` but not Bash.

## Decision

1. **Schema and supported subset**: Ordinary custom jobs accept the listed container, service, `defaults.run`, `snapshot`, `cancel-timeout-minutes`, and `cache-mode` forms. Container and service fields reuse their shared top-level definitions, including service `entrypoint` and `command`; unknown nested keys still fail. `cache-mode` accepts only `read`, `write`, `write-only`, or `none`. The shared permissions definition accepts `artifact-metadata` at both workflow and job scope.
2. **Lock output**: Container, defaults, snapshot, and cancellation-timeout values are rendered without dropping authored values. Service shorthand (`cache: redis:7`) is normalized to `{image: redis:7}` because the lock-file validator expects each service to be a mapping. `cache-mode` uses the existing compiler-specific lock-schema extension. Service ports remain supported; the documentation example omits host-port publication because a container job reaches its service by name.
3. **Input and permission safety**: Untrusted contexts remain rejected throughout container and service values, while registry credentials can use secret references and literal credentials remain covered by the existing lint rule. `artifact-metadata` follows the existing permission model and receives no automatic grant.
4. **Runtime compatibility**: The injected GH_HOST setup selects POSIX `sh` for custom container jobs, which may not include Bash. Host-runner jobs and safe-output jobs retain Bash. When a custom job supplies run defaults, compiler-injected run steps explicitly select their shell and workspace directory instead of inheriting those defaults; authored steps continue to inherit them, including sandboxed run steps, where the compiler applies the defaults inside the sandbox. Untrusted expressions in custom-job defaults are rejected.
5. **Built-in jobs**: Container, service, defaults, snapshot, cancellation-timeout, and cache-mode overrides remain rejected on compiler-owned built-in jobs. Existing permission customization and safe-output job configuration are unchanged.

## Alternatives Considered

1. **Duplicate GitHub's native field definitions for custom jobs.** Rejected because it can drift from the shared container and service definitions; references keep one source of truth.
2. **Relax the lock-file validator to accept string services.** Rejected because it changes a shared validation contract. Normalizing in the compiler keeps the validator unchanged.
3. **Accept the new job settings on built-in jobs.** Rejected because the compiler owns those jobs' runtime configuration.

## Consequences

Positive:

- Custom jobs preserve the requested supported job fields in the generated lock file, and invalid forms remain rejected.
- Custom-job and top-level container and service validation share one definition.
- `artifact-metadata` can be explicitly configured at workflow and job scope without changing default grants.
- Minimal custom-job container images can run the injected GH_HOST setup without requiring Bash.
- Built-in jobs fail early with a clear, actionable error.

Negative:

- Custom-job validation is now coupled to the top-level `container` and `services` schemas. Future changes there also affect custom jobs.
- The service-shorthand normalization duplicates knowledge of the lock-file validator's mapping requirement and must stay in sync with it.
- gh-aw's `cache-mode` is not present in the bundled upstream Actions language schema and continues to rely on the compiler's existing lock-validation extension.
- The change covers the requested fields only; it does not provide parity for every GitHub Actions job field or broaden built-in-job runtime customization.
