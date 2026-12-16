# Keep imported engine registrations local to resolution

- **Status:** Draft
- **Deciders:** Pending review (PR author: rabeckett)
- **Date:** 2026-12-16
- **PR:** [#89498](https://github.com/github/gh-aw/pull/89498)
- **Issue:** [#89492](https://github.com/github/gh-aw/issues/89492)

## Context

The reusable compiler resolves engine declarations from imports and from inline `engine:` definitions. Before this change, parsing temporarily replaced the engine registry and catalog held by the compiler. Two sources can declare the same engine name differently, so the definition in effect depended on which source was parsed last. Rendering the first source after parsing the second could therefore use the second source's definition. A failed import also had to leave the host unchanged.

The rendering host still supplies the engine adapters and its own offline lookup policy. Import precedence and offline lookup rules are outside this change.

## Decision

Each source resolves its engine declarations into its own registrations, built from a copy of the host's base catalog.

- **Per source.** Each file, string input, or effective-config resolution creates an `engineRegistrations` value. Imported and inline declarations are registered only in that value. Parsing no longer swaps the compiler's engines. `finishFile` clears per-file run state and leaves the host catalog untouched.
- **Per worker.** `CloneForWorker` starts each worker with fresh registrations, so workers do not share declarations made during a parse.
- **Carried with the workflow.** `WorkflowData.EngineDefinitions` holds only source-declared definitions and a detached copy of the selected definition. Adapters, offline lookup and host-supplied definitions remain with the rendering host.

## Alternatives Considered

1. **Keep swap-and-restore on the compiler.** Restoring the host catalog after each parse keeps the existing call graph. The compiler is still mutated during a parse, so an interleaved parse or a failure between steps depends on restore ordering. This is the behavior the change removes.
2. **Use one shared writable catalog keyed by source.** This keeps a single registry, but every lookup depends on a source key, and parse, render and worker paths still share mutable state. The shared-write hazard remains.
3. **Copy the host catalog, including adapters, into each workflow.** The workflow would render without the host. This would place executable engines in the workflow model, which issue #89492 lists as a non-goal, and would move offline lookup policy out of the host.

## Consequences

**Positive**

- A failed import or duplicate engine declaration no longer changes the host. The updated host-contract tests check that the host registry does not gain the imported engine after a failed parse.
- Parsing and rendering can interleave. A workflow renders with the declarations it parsed, not with the most recent parse (`TestCompilerInterleavedEngineCatalog`).
- Workers no longer share parse-time declarations, as enforced by the updated `TestCompilerWorkerFieldOwnership`.

**Negative**

- Each source resolution clones the base catalog to build its indexes. The added copy cost per parse or inspection is not measured in this PR.
- Declarations no longer leak between workflows. A workflow that relied on an import from an earlier parse now fails with `unknown engine`, as the updated `TestSetupEngineAndImports_ImportedEngineDoesNotLeakAcrossWorkflows` shows. Callers must include the import in the same source.
- New receiver types (`engineResolution`, `engineRegistrations`) and renamed call sites make the resolution path harder for maintainers to follow.

*Drafted by the Design Decision Gate and pending review by the PR author.*
