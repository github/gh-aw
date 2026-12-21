# ADR-90963: Separate engine settings from the assembled workflow

**Date**: 2026-12-21
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: [#90963](https://github.com/github/gh-aw/pull/90963)
**Linked issue**: [#90957](https://github.com/github/gh-aw/issues/90957)

## Context

Reading a single engine declaration pulled in the full assembled workflow model. The engine reader in `pkg/workflow/engineconfig` imported `pkg/workflow/model`, which also carries the features of all 33 workflow areas. A reader that only needs budgets and model policy therefore depended on unrelated workflow features.

The engine settings types (`EngineConfig`, `EngineAuthConfig`, `AuthDefinition`, `RequestShape`, `LLMProvider`, and related types) were defined in `pkg/workflow/model`, so the reader and the workflow could only share them through that package.

Behavior that must hold after the change, as stated in the linked issue and the PR body:

- A local model preference still keeps authentication imported from an engine.
- An explicit cooldown of zero still disables the wait, and an omitted cooldown keeps the default.
- Existing Go callers keep the same names, constants, and methods.
- Serialized settings and authentication requirements are unchanged.

Non-goals from the issue: moving engine definitions or execution adapters, adding settings, and changing import precedence, authentication, routing policy, or installation behavior.

## Decision

Move the engine settings types and constants into a new package, `pkg/workflow/model/engine`, which has no dependency on the assembled workflow model.

- The engine reader (`pkg/workflow/engineconfig`) and the workflow both import `pkg/workflow/model/engine`. Settings are shared directly, with no copying or conversion.
- `pkg/workflow/model` and `pkg/workflow` keep type aliases and constants for the moved names, so existing Go source compiles unchanged.
- The package comment in `pkg/workflow/model/engine/engine.go` records ownership: the package holds settings shared by the authored engine decoder and the resolved workflow.

The decoder still owns authored input. Engine definitions, capabilities and the resolved workflow remain in `pkg/workflow/model`.

## Alternatives Considered

1. **Keep settings in `pkg/workflow/model` and leave the reader importing it (status quo).** Rejected. The reader stays coupled to the assembled model and its unrelated workflow features, which is the problem #90957 describes.
2. **Give the reader its own settings types and copy or convert them into workflow types.** Rejected. The issue's acceptance criteria require the reader and the workflow to use the same settings without copying or converting them. Conversion also adds a drift risk between two copies.
3. **Also move engine definitions and execution adapters into the new package.** Rejected for this change. The issue lists this as a non-goal, so the scope is limited to settings.

## Consequences

**Positive**

- The reader and its tests no longer import the assembled workflow model. Reading one engine declaration no longer needs the unrelated workflow features.
- The reader and the workflow share one settings type, so there is no copy to keep in sync.
- Existing Go names keep working through aliases. The PR adds tests that check alias identity, JSON and YAML serialization, and the cooldown and authentication cases.

**Negative**

- Reflection reports the new defining package for the moved types. For example, `%T` prints `engine.EngineConfig` instead of `model.EngineConfig`.
- Go callers following an alias must navigate to the new package to find the definition.

Drafted by the Design Decision Gate and reviewed by the PR author.
