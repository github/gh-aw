# ADR-92459: Build Sandbox and Model Routing Steps from Named Fields

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92459, issue #92446, ADR-92419 (build shared workflow steps from named fields)

## Context

The compiler built sandbox, container, enclave, NVX, and model routing steps as YAML text. Each builder decided its own indentation and quoting. Checking a value such as a model selector required reading that text back.

These steps set the limits a run works within. A sandboxed run step has network rules, mounted folders, and a memory limit. Issue #92446 asks that these values be fields that a check can read. Behavior is not meant to change: the PR does not change sandbox limits, versions, or routing decisions.

## Decision

Build sandbox, container image, enclave, NVX, and model routing steps as typed `actions.Step` values with named fields. Render them through the shared renderer defined in ADR-92419. Specifically:

- Authored run scripts keep their existing handling. The compiler validates the network rules, mounts, and memory limit before building the firewall configuration and shell arguments.
- The model selector is written as an environment value, not as text inserted into YAML.
- Each builder takes only the settings and workflow sections it uses. For example, `generateMicroVMRunnerGuard` takes `engineInput`.
- Text-allowlist entries for the replaced builders are removed. No new allowlist entries are added.

All 384 repository workflows compiled without file changes. The same 255 warnings appeared in the same order with one and four workers.

## Alternatives Considered

- **Keep text builders and add allowlist entries.** Rejected in ADR-92419 for the same reasons: each new builder adds an exception, and quoting bugs stay in each builder.
- **Convert only sandbox run steps and leave model routing as text.** This gives a smaller diff. The routing steps would keep the quoting risk, and the model selector would still be inserted into YAML text.
- **Convert every remaining legacy text step in one change.** This gives one representation everywhere, but the lock-file diff would be much larger and the work would exceed issue #92446.

## Consequences

**Positive**

- Sandbox limits and routing settings are fields that a check can read, not text inside YAML.
- The model selector is an environment value, so it is no longer interpolated into YAML text.
- Narrower input types show which settings each builder depends on.
- The compiler no longer needs exceptions for the converted builders.

**Negative**

- Legacy text fragments and typed steps coexist during the transition, so readers must handle both.
- Tests that used to inspect intermediate YAML must now check the assembled job or render the step first. For example, the shared renderer quotes the AWF version even when a builder previously omitted the quotes.

Drafted by the Design Decision Gate and reviewed by the PR author.
