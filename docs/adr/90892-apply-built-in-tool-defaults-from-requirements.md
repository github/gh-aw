# Apply built-in tool defaults from explicit requirements

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-20
- **PR:** [#90892](https://github.com/github/gh-aw/pull/90892)
- **Issue:** [#90891](https://github.com/github/gh-aw/issues/90891)
- **Related:** [ADR-90881](90881-decode-built-in-tool-settings-without-compiler.md) (decodes tool settings without the compiler and keeps defaults in the compiler)

## Context

After ADR-90881, `toolconfig.Decode` turns the tools map into typed settings without applying defaults. The defaults were still applied by `applyToolsDefaults` in `pkg/workflow/tools.go`. That function read three policies directly from the workflow: sandboxing, steering (`safeoutputs.SteeringEnabled`) and Git commands (`safeoutputs.NeedsGitCommands`). Because the rules lived in the compiler package, testing them required compiler initialization.

Issue #90891 asks for defaulting to be a separate step after decoding. The step needs to know whether sandboxing, steering and Git commands are required, but not how the workflow chose those policies. The issue also requires that:

- explicit refusals survive defaulting, except for the existing exceptions (Git commands override `bash: false`, and steering keeps issue read access with `github: false`);
- GitHub defaults to read-only access;
- applying defaults twice yields identical settings and command order, with no duplicate grants;
- invalid Bash settings still fail validation before defaulting can hide them.

ADR-90881 rejected "move defaults into `toolconfig`" because those steps needed compiler context. This change reduces that context to three booleans.

## Decision

Move the defaulting rules into `pkg/workflow/toolconfig/defaults.go`:

- `toolconfig.Requirements{Sandbox, Steering, GitCommands bool}` carries the three resolved policies.
- `toolconfig.ApplyDefaults(*model.ToolsConfig, Requirements)` updates validated settings in place. A `DefaultsApplied` guard makes later calls no-ops.
- `applyToolsDefaults` in `pkg/workflow/tools.go` maps the workflow's outputs to `Requirements` and delegates. It does not add any rules of its own.

The moved branches match the previous compiler implementation. The PR body states that effective permissions do not change. Defaults still run after validation and do not change which safe outputs need Git, who can steer, token permissions, or how engines enforce restrictions.

## Alternatives Considered

- **Keep the rules in `applyToolsDefaults`.** Rejected: the rules stay testable only through the compiler, which the issue excludes.
- **Pass `*SafeOutputsConfig` into `toolconfig`.** Rejected: the package would need to know how each policy was chosen, which the issue excludes. Explicit booleans keep that choice in the compiler.
- **Apply defaults inside `toolconfig.Decode`.** Rejected: authored refusals must be recorded before defaults run (ADR-90881, `ExplicitlyDisabledTools`). Folding defaults into `Decode` would blur authored settings and defaulted values.

## Consequences

**Positive**

- `TestApplyDefaults` in `decode_test.go` covers defaulting with `Decode` and `ApplyDefaults`, without compiler initialization.
- Idempotence is tested: a second call leaves `ToMap()` unchanged and does not duplicate command grants.
- The compiler adapter is reduced to mapping three inputs.

**Negative**

- The `DefaultsApplied` guard silently ignores later calls, even with different `Requirements`. Callers must choose requirements before the first call.
- `ApplyDefaults` mutates the model in place. Callers that need the pre-default view must copy it first.
- ADR-90881 says defaults stay in the compiler. That is now true only for choosing the requirements. Its text needs a follow-up note.
