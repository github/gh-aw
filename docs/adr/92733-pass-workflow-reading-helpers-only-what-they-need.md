# ADR-92733: Pass Workflow Reading Helpers Only What They Need

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author), inferred from PR metadata; not confirmed by a reviewer\
**Related**: PR #92733, issue #92725

## Context

Helpers that read a workflow and work out its settings (imports, schedules, roles, tools, engine detection, runtime detection) often take a whole compiler (`*Compiler`), a resolver (`*resolver`), a build operation, a build context, or a complete `WorkflowData`, even when they use one or two values from it. Issue #92725 asks for these inputs to be narrowed. Its example: turning a friendly schedule into a cron entry needs the schedule text and the workflow name, not the compiler.

The diff shows the pattern across about 111 files under `pkg/workflow/`. Examples:

- `recordLowSeverityWarning` moves from a compilation receiver to a function that takes a `*diagnostics.Reporter`.
- `emitMainWorkflowWarnings`, `warnDeprecatedFrontmatterFields`, and `emitGeminiDeprecationNotice` take a reporter instead of a resolver.
- `resolveNetwork`, `resolveSandbox`, and `resolveBudgets` drop their resolver receivers.
- `workflowStrict` takes a `workflowpolicy.Resolved` instead of `*WorkflowData`.
- `stepBuildContext` takes frontmatter and imports instead of full workflow data.
- `newResolver` receives explicit settings, services, engine binding, and diagnostics sink values.

Scope exceptions for this code also exist in `pkg/linters/broadparam/exceptions.txt`, which this PR removes.

## Decision

Pass each reading helper the values it uses: a reporter for warnings, or the specific settings, services, engine binding, policy, or workflow section it reads. Do not pass a compiler, resolver, file being read, build, or whole `WorkflowData` when less is enough. Remove unused inputs and the scope exceptions for this code.

Some helpers gain an explicit section argument where they previously reached into the resolver (for example, `validateAdaptiveRouting` now takes `data *WorkflowData`). The rule is to make each dependency visible, not to minimize parameter count.

Public compiler calls, generated workflows, lock files, warnings, and errors must remain unchanged. Checks, job builders, and engine decisions are out of scope.

## Alternatives Considered

1. **Keep the receivers and remove only unused fields.** This gives a smaller diff, but the helper can still reach the whole compiler or resolver, so its real inputs stay hidden.
2. **Move the helpers into a new package or a shared options struct.** This lengthens the dependency list and moves the same dependencies across a boundary without narrowing them.
3. **Leave the code as is.** Helpers keep reaching into the compiler, so reviewers and tests cannot tell what a helper reads.

## Consequences

**Positive**

- Each helper's signature shows what it reads, so tests can supply only the values it needs.
- Unused inputs and the scope exceptions in `pkg/linters/broadparam/exceptions.txt` are removed, so the linter covers this code.

**Negative**

- Callers now choose and pass inputs, so changing a helper's dependencies touches its callers. The change spans about 111 files.
- Warning order and diagnostic replay must stay the same. This is only confirmed by the unchanged-output checks in the test suite, not by the signatures themselves.
