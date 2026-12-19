# ADR-90260: Preserve workflow inputs named `ref` in dispatch tools

**Date**: 2026-12-19\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Each dispatch-workflow tool exposes the target worker's `workflow_dispatch` inputs as tool arguments. The tool also accepts a branch or tag override subject to `allowed-refs`, which defaults to the repository's default branch when omitted.

Before this change, the override was named `ref`, and the tool loader consumed every `ref` argument as the dispatch override. A worker that declares its own `ref` input therefore never received that value in `inputs.ref`. A value not matching the explicit or implicit allowlist was rejected as a dispatch ref. Issue #90246 reports this behavior, and this PR closes it.

A flat argument object cannot carry two different meanings for the name `ref`: worker data and the dispatch branch selector.

### Decision

- When a worker declares an input named `ref`, the generated tool treats `ref` as worker data and forwards it as `inputs.ref`.
- The same separation applies to other spellings that normalize to `ref`, such as `REF`. The dispatch branch override then uses `dispatch-ref`. If that name collides with a worker input after MCP normalization (lowercase, with hyphens converted to underscores), the override uses the first noncolliding numbered name (`dispatch-ref-2`, `dispatch-ref-3`, and so on). The override is still validated against the explicit or implicit allowlist.
- If the effective allowlist is empty, the tool exposes no override parameter for a worker that declares `ref`.
- Workers without an input that normalizes to `ref` keep the existing `ref` override and calling convention.

The generator records the chosen override argument name in `_dispatch_ref_parameter`. The loader reads that name, maps the argument to the top-level dispatch `ref`, and removes it from the workflow inputs.

### Alternatives Considered

1. **Nested input object** (for example, worker inputs under `inputs` and dispatch controls at the top level). This separates the two namespaces fully, but it changes the argument shape for every dispatch tool, including workers that have no `ref` input. Not selected because it breaks existing callers that do not need the change.
2. **Keep `ref` as the override and drop or reject a worker `ref` input.** This is the behavior before this change. It leaves the reported bug in place: the worker never receives its input.
3. **Always rename the override to `dispatch-ref`.** This avoids per-worker naming, but it changes the calling convention for workers that do not declare `ref`. Not selected for compatibility.

### Consequences

**Positive**

- A worker's `ref` input reaches the dispatched workflow as `inputs.ref`, with or without `allowed-refs`.
- Branch overrides keep the existing allowlist validation, and workers without a `ref` input see no change.

**Negative**

- The override argument name depends on the worker's inputs (`dispatch-ref`, `dispatch-ref-2`, ...). Callers must read the generated schema rather than assume a fixed name.
- In the raw `dispatch_workflow` payload, `ref` means the top-level override while `inputs.ref` carries worker data. Readers of that payload can confuse the two.

### Verification Evidence

- `TestDispatchWorkflowRefInputContract` passes compiled tools through MCP normalization, the loader, and the dispatch handler for default, allowed, and disallowed refs, including a legacy caller.
- `TestGenerateDispatchWorkflowToolRefAliasCollision` checks normalized alias selection, including numbered names.
