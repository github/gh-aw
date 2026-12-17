# Isolate per-workflow run state and workflow-local engine catalog

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-15
- **PR:** [#88818](https://github.com/github/gh-aw/pull/88818)
- **Issue:** [#88799](https://github.com/github/gh-aw/issues/88799)

## Context

The workflow compiler keeps long-lived caches, batch accumulators, and host settings on one mutable `Compiler` struct. Per-workflow state was reset in three separate places (parse, compile, and job building), each through an overlapping subset of fields. Workflow-local engine registrations were also stored on the shared compiler.

Problems, as described in issue #88799:

- A parsed workflow retained its selected engine definition, but some lookups during compilation still read the compiler's most recent catalog. Parsing a second workflow could change which engine the first one used. Retrying a workflow could also change its sandboxed step numbers.
- Compile-run scratch (activation-omission flag, sandboxed step counter, resolved agent-job dependencies, and lint deduplication flag) lived on `WorkflowData` or `Compiler`. A failed compile could leave partial state that affected the next compile.

Constraints:

- Lock-file output does not change. The PR reports all 381 repository workflows recompiled with zero lock-file changes.
- Compiler option setters, batch getters, and process globals are out of scope (issue non-goals).
- Batch reporting is unchanged, so long-lived caches and batch accumulators must keep their current behavior.

## Decision

The reusable `Compiler` supplies configured defaults, base registrations, shared lookup services and reporting. It never installs a current build. Three lifetimes replace the original reset-and-restore mechanism:

- **Resolution** interprets one source and its imports using private registration indexes. The [resolved workflow](./89221-separate-resolved-workflows-from-compilation.md) carries declarations and the parsed sandboxed-step count, not executable adapters or a job graph.
- **Compilation** uses a working copy of the supplied workflow and binds its declarations to the receiving host's adapters. Each call owns its decisions, caches, job graph and generated-step evidence. The agent, safe outputs and prepared Claim adapters receive the same step history explicitly. A failed build can be discarded without restoring a catalog or clearing a graph on the host.
- **File attempt** covers resolution and any subsequent compilation, even if either fails. A worker keeps observed reads and pending effects for ordered replay, not the build. The parent publishes only accepted outcomes. Immediate reporting still goes to the configured destination.

## Alternatives Considered

1. **Keep resetting overlapping fields on the long-lived compiler.** Rejected. This is the current pattern. Reset logic is spread across three phases, every new field needs the correct reset point, and a failed compile must clean up the right subset. The PR removes this pattern.
2. **Create a new `Compiler` for each workflow.** This would either lose the shared caches and batch reporting or require a separate mechanism to share them. Keeping those on the compiler preserves their current behavior.
3. **Key a shared engine catalog by workflow path.** A second parse of the same path could still replace an earlier parse's registrations. Keeping declarations on the resolved workflow avoids this dependency.

## Consequences

**Positive**

- Interleaved parses no longer change another workflow's engine resolution. `TestCompilerInterleavedEngineCatalog` covers this.
- A failed compile leaves no state for the next compile. `TestCompilerFailedRunIsolation` covers this.
- Lock-file output is unchanged across all repository workflows.
- Pointer-keyed per-compile caches can be retired because the run bounds their lifetime to one compile.

**Negative**

- Public Go API change: `WorkflowData.AgentJobNeeds` is removed. Callers must read `jobs.agent.needs` from the generated YAML instead.
- Entry points still need to deliver completed observations and release shared service bindings on failure as well as success.
- Each compile allocates new job, step-order, and artifact trackers while reusing the parsed engine definitions.
- Per-parse state and per-compile state now live in different owners. Contributors must choose the right one for each new field.

Reviewed by the PR author.
