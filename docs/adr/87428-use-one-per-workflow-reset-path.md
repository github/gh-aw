# ADR-87428: Use One Per-Workflow Reset Path for Every Parse and Compile Entry Point

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87416](https://github.com/github/gh-aw/issues/87416), [PR #87428](https://github.com/github/gh-aw/pull/87428)

## Context

The workflow compiler (`pkg/workflow`) keeps per-workflow state on a long-lived `Compiler`. The command line reuses one compiler across a batch of workflows. Before this PR, each entry point reset that state by hand, and the file-based and string-based copies had drifted apart:

- `ParseWorkflowString` did not reset custom engine registrations, so an engine registered by an earlier parse could still be resolved.
- `CompileToYAML` did not reset `wildcardAppTokenSteps`, so tracking from an earlier compile could persist.
- `ParseWorkflowString` set `contentOverride` and `inlinePrompt` on the shared compiler. `contentOverride` was cleared only at the end of `CompileToYAML`, so a failed string parse left its content behind. A later file parse read that content when it derived the workflow name, and the online engine release check was skipped based on the same field.

Long-lived state (compiler options, shared action, import, and release caches, batch warning lists, and the caller-supplied `workflowIdentifier`) must survive between workflows.

## Decision

1. Add two shared helpers in `pkg/workflow/compiler.go`:
   - `resetForParse(markdownPath)` resets per-workflow parse state: the markdown path, GHES compatibility, the engine registry and catalog, and schedule parse state. It is called from `ParseWorkflowFile`, `ParseWorkflowString`, and `resolveEffectiveEngineConfig`.
   - `resetForCompile(workflowData, markdownPath)` resets per-workflow compile state: the markdown path, step-order tracker, wildcard app-token steps, schedule state, the artifact manager, and the GHES flag on `workflowData`. It is called from `CompileWorkflowData` and `CompileToYAML`.
2. Remove `Compiler.contentOverride`. `ParseWorkflowString` marks the returned `WorkflowData` with a new `stringSource` field. Compile-time behavior reads that field: `usesInlinePrompt(data)` checks `c.inlinePrompt || data.stringSource`, and `engineReleaseMetadata(target, now, stringSource)` skips online release lookups for string-sourced workflows. The flag is copied to behavior-engine detectors in `engine_release_cooldown.go`.
3. Scope mode flags to a single call. `ParseWorkflowString` restores `inlinePrompt` in a deferred call, and `CompileToYAML` restores `skipHeader` the same way.
4. Keep long-lived state outside both resets.

## Alternatives Considered

- **Keep the per-entry-point reset blocks and fix each drift case.** Rejected. The pre-PR code had four copies of the reset logic, and they diverged in exactly the places the new tests cover. Each new entry point would need the same audit.
- **Keep string-source state on the shared `Compiler` and clear it in a deferred cleanup.** Rejected. This is the pre-PR `contentOverride` design. Clearing happened only in `CompileToYAML`, so a parse that failed before compile left state behind. Carrying the mode on `WorkflowData` ties it to the workflow it describes.

## Consequences

**Positive**
- File-based and string-based parse and compile share one reset per phase, so the drift in the removed blocks cannot reappear for those entry points.
- Reusing one compiler across a mixed batch no longer leaks engine registrations, wildcard app-token state, or string-only modes. Two new tests in `pkg/workflow/compiler_string_api_test.go` cover these cases.
- Inline-prompt and offline release behavior belong to the workflow they describe. A file compile after a failed string parse keeps its own name, prompt reference, and online release check.

**Negative**
- Correctness depends on call order. `resetForParse` replaces the engine registry, so a caller that parses several workflows before compiling them may see only the most recent parse's custom engines. The diff does not show whether any caller does this. This is an unverified hypothesis.
- `stringSource` must be copied by hand to any configuration derived from `WorkflowData`. The diff shows one such copy in `engine_release_cooldown.go`. A missed copy would let a string-sourced detector perform online release lookups.
- `resolveEffectiveEngineConfig` now also resets the markdown path, schedule state, and GHES compatibility. Previously it reset only the engine registry, so its side effects grow.
- `engineReleaseMetadata` gains a boolean parameter, and every caller must pass the string-source flag explicitly.
