# ADR-90879: Use the checkout package to identify the workspace

- **Status**: Accepted
- **Deciders**: rabeckett (PR author)
- **Date**: 2026-12-20
- **Pull request**: #90879
- **Related issue**: #90874

## Context

Git configuration, language servers and patch preparation all need to locate the current checkout. Readers used to construct a job-specific `CheckoutManager` for these lookups or scan declarations themselves. The current checkout can be distinct from both the default checkout and the repository at the workspace root.

The following must not change:

- Step rendering, custom checkout detection, Go version selection, and where patches are published (non-goals of the issue).
- Trial and development jobs keep their existing root-replacement decisions. The compiler still makes that choice.
- A skipped default checkout still allows an explicitly configured current or external target.

## Decision

Make `pkg/workflow/feature/checkout` the single source of workspace answers, computed from the merged checkout result:

- `Merged.Default()` returns the selected workspace override, which may be nil. It is not necessarily the current checkout.
- `Merged.Workspace()` returns `Workspace{HasCurrent, CurrentPath, CurrentRepository, RootRepository, HasExternalRoot}`. The first `current: true` entry sets the current repository and path. The last external root in step order sets the root repository. A `./src` current checkout selects `src` without replacing the root. An external checkout at `.` replaces the root.
- `Target.RepositoryName()` supplies the wiki suffix for lookup and rendering without doubling an existing suffix.
- `CheckoutManager` keeps step and credential preparation for each job. Its getters delegate to the merged result.

## Alternatives Considered

1. **Keep the `CheckoutManager` getters as the reader API.** This couples read-only callers to mutable job settings they do not need.
2. **Add a separate workspace helper in `pkg/workflow` that re-implements the rules.** This would give readers their own answers. It was rejected because it creates a second set of workspace rules, which the issue's acceptance criteria forbid.
3. **Move the workspace answers into the checkout package (chosen).** The rules sit next to the merge they depend on, and readers take the answers without preparing steps. Trial and development root decisions stay in the compiler.

## Consequences

**Positive**

- One definition of default, current, and external-root selection. `TestWorkspace` in `feature/checkout/merge_test.go` covers absent selections, `./src` current checkouts, root replacement, and wiki names with exactly one `.wiki` suffix.
- Readers no longer prepare checkout steps to locate a repository, and wiki naming has one implementation.
- Git configuration, LSP MCP, and patch preparation agree on the same current repository and path.

**Negative**

- Readers now depend on the merge semantics in `feature/checkout`, so a change to `Merge` affects every reader at once.
- Independent readers can still merge separately. Each reader reuses its result for related questions rather than caching job-specific state on parsed workflows.
- Trial and development root handling still lives in the compiler, so readers must check trial mode separately from the shared answer.

Drafted by the Design Decision Gate and reviewed by the PR author.
