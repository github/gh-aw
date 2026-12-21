# ADR-91394: Accept container and service images in custom jobs

**Date**: 2026-12-21
**Status**: Draft
**PR**: #91394

## Context

Custom jobs declared under frontmatter `jobs:` rejected the GitHub Actions forms for `container` and `services`. In `pkg/parser/schemas/main_workflow_schema.json`, the custom-job `container` was an object with `additionalProperties: false` and no `properties`, and each `services` entry had the same shape. Both `container: node:24` and `container: {image: node:24}` failed validation, as did `services: {cache: redis:7}`. Issue #91279 reports this and proposes mirroring GitHub's container and service-container schemas.

Built-in jobs (for example `agent`) are augmented by the compiler, so their container configuration is compiler-owned. Lock-file validation also expects every service entry to be a mapping, not a string.

Forces:

- Users expect the same container and service forms that GitHub Actions accepts.
- Top-level `container` and `services` already define the complete valid shape, including `ports`.
- Compiler-owned built-in jobs must not accept user-supplied containers.

## Decision

1. **Schema**: Custom-job `container` and `services` reference the top-level `#/properties/container` and `#/properties/services` definitions instead of inline empty objects. Both string shorthand and mapping forms validate, and unknown nested keys still fail.
2. **Lock output**: Container shorthand and mappings are emitted through the existing container formatter. Service shorthand (`cache: redis:7`) is normalized to `{image: redis:7}` before emission so the lock-file validator accepts it.
3. **Built-in jobs**: `container` and `services` on built-in jobs are rejected at compile time with a message directing users to a custom job.
4. Safe-output jobs, `permissions`, and other custom-job fields are unchanged.

## Alternatives Considered

1. **Copy GitHub's container and service property lists into the custom-job definition.** Rejected because it duplicates the top-level definition and would drift from it. The `$ref` approach keeps one source of truth.
2. **Allow only `image` in custom-job `container` and `services`.** Rejected because it drops options such as `ports`, `env`, and `volumes`. The reproduction in #91279 and the PR's test cases use `ports`.
3. **Relax the lock-file validator to accept string services.** Rejected because it changes a shared validation contract. Normalizing in the compiler keeps the validator unchanged.
4. **Accept `container` and `services` on built-in jobs too.** Rejected because the compiler owns those jobs' runtime configuration.

## Consequences

Positive:

- Custom jobs accept the GitHub Actions forms for `container` and `services`, including service options such as `ports`.
- Custom-job and top-level container and service validation share one definition.
- Built-in jobs fail early with a clear, actionable error.

Negative:

- Custom-job validation is now coupled to the top-level `container` and `services` schemas. Future changes there also affect custom jobs.
- The service-shorthand normalization duplicates knowledge of the lock-file validator's mapping requirement and must stay in sync with it.
- Issue #91279 also lists `defaults`, `cache-mode`, `snapshot`, `cancel-timeout-minutes`, and the `artifact-metadata` permission. This PR does not address them. The `Fixes #91279` reference would close the issue although those items remain open.
