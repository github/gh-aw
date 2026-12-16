# Bind declared engines to the compiling host

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89497](https://github.com/github/gh-aw/pull/89497)
- **Issue:** [#89491](https://github.com/github/gh-aw/issues/89491)

## Context

A workflow can declare a custom engine, either through an import, inline in
its frontmatter, or as a directly supplied definition. The declaration says
what the workflow wants; the implementation has to come from the host that
compiles it. These can be different hosts. For example, an editor may resolve
a workflow and hand it to another host.

Before this change, compile validation relied on state installed on the shared
compiler. `resetForCompile` copied the workflow's declared definitions into
the compiler's engine catalog and registered declared runtimes on the
compiler's registry, and validators read that state through the compiler. A
failed registration could leave the host partly changed for the next build,
and validation and generation depended on mutable compiler state rather than
one value for the build.

## Decision

Prepare one engine binding per build and pass it explicitly.

- **At build start** (`startCompile`), create a binding from the receiving
  host. It has a clone of the host's catalog with the host's offline and
  version settings, plus the workflow's declared definitions and runtimes
  registered into that binding only.
- **During validation**, pass the binding to `validateWorkflowData` and to the
  validators that need engine resolution, instead of reading compiler-level
  registries.
- **After validation succeeds**, store the binding on the compiler so
  generation reuses it. Generation does not register declared runtimes again.
- **On failure**, return the registration error from the build. The host's
  base registrations and the supplied `WorkflowData` are not changed, so the
  next build starts from the host's own state.

## Alternatives Considered

- **Keep installing declared runtimes on the compiler and restore them on
  every error path.** This keeps the shared mutable state that caused the
  problem, and each new error path would need its own restore logic.
- **Register declared runtimes again during generation.** Validation and
  generation could then resolve the same declaration differently, and the
  registration work would run twice per build.
- **Resolve implementations when the workflow is parsed and store them in
  `WorkflowData`.** This would tie a portable declaration to the host that
  parsed it, which is the coupling this change is meant to remove.

## Consequences

**Positive**

- Validation and generation for one build share one binding, so the engine
  choices cannot drift between the two phases.
- A declaration compiled on two hosts uses each host's implementation, and
  the base registrations and workflow data stay unchanged. This is covered by
  `TestCompileValidationUsesLocalEngines`, which checks imported, inline, and
  direct declarations, including the protected verification host.
- A failed declared-runtime registration returns an error without changing the
  host for the next build.

**Negative**

- The engine binding is now a parameter on about fifteen validation and
  emission helpers. This adds churn, and a new validator that reads a
  compiler-level registry instead of the binding would not be caught by the
  compiler.
- Test helpers need a shim (`resetForCompile` in
  `compiler_test_helpers_test.go`) so builder fixtures that skip validation
  still get a generation binding.
- Issue #89491 asks for the difference between resolving declarations and
  choosing implementations for one build to be documented. The PR's changed
  files contain no documentation, so this remains open.

*Drafted by the Design Decision Gate; pending author review.*
