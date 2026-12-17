# Bind declared engines to the compiling host

- **Status:** Accepted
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

Resolution records definitions and declared runtimes in the workflow, not
the parser's executable adapters. Previously, compilation installed a working
catalog on the compiler before registration finished. Cleanup restored the
host even on failure, but validators depended on the currently installed
catalog.

## Decision

Prepare one engine binding per build and pass it explicitly.

- **At build start** (`startCompile`), create a binding from the receiving
  host. It has a clone of the host's catalog with the host's offline and
  version settings, plus the workflow's declared definitions and runtimes
  registered into that binding only.
- **During validation**, pass the binding to `validateWorkflowData` and to the
  validators that need engine resolution, instead of reading compiler-level
  registries.
- **After validation succeeds**, give the current run that same binding for
  generation. Generation does not register declared runtimes again.
- **On failure**, return the registration error from the build. The host's
  base registrations and the supplied `WorkflowData` are not changed, so the
  next build starts from the host's own state.

## Alternatives Considered

- **Keep relying on cleanup to restore the compiler.** This leaves the
  validators dependent on a particular sequence of mutations.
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

- Validators that also use compiler services must take the binding explicitly.
  Reading the compiler's catalog during validation would miss local declarations.
- Generation still reads the current run. Builder tests that skip validation
  must supply its binding directly.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
