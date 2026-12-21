# ADR-91394: Accept container and service images in custom jobs

**Date**: 2026-12-21
**Status**: Draft
**PR**: #91394

## Context

Custom jobs declared under frontmatter `jobs:` rejected the GitHub Actions forms for `container` and `services`. In `pkg/parser/schemas/main_workflow_schema.json`, the custom-job `container` was an object with `additionalProperties: false` and no `properties`, and each `services` entry had the same shape. Both `container: node:24` and `container: {image: node:24}` failed validation, as did `services: {cache: redis:7}`. Issue #91279 reports this and proposes support for these image forms in ordinary custom jobs.

Built-in jobs (for example `agent`) are augmented by the compiler, so their container configuration is compiler-owned. Lock-file validation also expects every service entry to be a mapping, not a string. Container and service inputs remain schema-validated, including unknown-key rejection, and the existing credential lint rejects literal registry credentials while allowing secret references.

The supported custom-job subset reuses the top-level schemas for the `container` and `services` fields. It is not intended to provide parity for other job fields or compiler-owned built-in jobs.

Forces:

- Users need common container and service image forms in ordinary custom jobs.
- Top-level `container` and `services` already define the complete valid shape, including `ports`.
- Compiler-owned built-in jobs must not accept user-supplied containers.
- The injected GH_HOST step must run in minimal container images that provide POSIX `sh` but not Bash.

## Decision

1. **Scope and schema**: Only ordinary custom jobs accept `container` and named `services`. They reference the top-level `#/properties/container` and `#/properties/services` definitions instead of inline empty objects. String shorthand and mappings validate against the supported image, credentials, environment, port, volume, and options fields; unknown nested keys still fail. Untrusted contexts such as `github.event`, `inputs`, and step outputs are rejected throughout these values, while registry credentials can use secret references. Literal credential values are reported by the existing lint rule.
2. **Lock output**: Container shorthand and mappings are emitted through the existing container formatter. Service shorthand (`cache: redis:7`) is normalized to `{image: redis:7}` before emission so the lock-file validator accepts it. Service ports remain supported; the documentation example omits host-port publication because a container job reaches its service by name.
3. **Runtime compatibility**: The injected GH_HOST setup selects POSIX `sh` for custom container jobs, which may not include Bash. Host-runner jobs and safe-output jobs retain Bash.
4. **Built-in jobs**: `container` and `services` on built-in jobs are rejected at compile time with a message directing users to a custom job.
5. Safe-output job configuration, `permissions`, and other job fields are unchanged.

## Alternatives Considered

1. **Copy GitHub's container and service property lists into the custom-job definition.** Rejected because it duplicates the top-level definition and would drift from it. The `$ref` approach keeps one source of truth.
2. **Allow only `image` in custom-job `container` and `services`.** Rejected because it drops options such as `ports`, `env`, and `volumes`. The reproduction in #91279 and the PR's test cases use `ports`.
3. **Relax the lock-file validator to accept string services.** Rejected because it changes a shared validation contract. Normalizing in the compiler keeps the validator unchanged.
4. **Accept `container` and `services` on built-in jobs too.** Rejected because the compiler owns those jobs' runtime configuration.

## Consequences

Positive:

- Custom jobs accept the GitHub Actions forms for `container` and `services`, including service options such as `ports`.
- Custom-job and top-level container and service validation share one definition.
- Minimal custom-job container images can run the injected GH_HOST setup without requiring Bash.
- Built-in jobs fail early with a clear, actionable error.

Negative:

- Custom-job validation is now coupled to the top-level `container` and `services` schemas. Future changes there also affect custom jobs.
- The service-shorthand normalization duplicates knowledge of the lock-file validator's mapping requirement and must stay in sync with it.
- The supported change is limited to the custom-job `container` and `services` fields; it does not broaden other job fields, permissions, or built-in-job customization.
- Issue #91279 also lists `defaults`, `cache-mode`, `snapshot`, `cancel-timeout-minutes`, and the `artifact-metadata` permission. This PR does not address them. The `Fixes #91279` reference would close the issue although those items remain open.
