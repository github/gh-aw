# ADR-90879: Use the checkout package to identify the workspace

- **Status**: Draft
- **Deciders**: rabeckett (PR author)
- **Date**: 2026-12-20
- **Pull request**: #90879
- **Related issue**: #90874

## Context

Several compiler readers need to answer workspace questions without preparing checkout steps: which repository is current, where the current checkout lives, and whether an external repository replaces the workspace root. Before this change, each reader built a `CheckoutManager` to answer them, or repeated its own loop over the merged entries. The answers were spread across `checkout_manager.go`, `checkout_credentials_render.go`, `git_configuration_steps.go`, `lsp_mcp.go`, `safe_outputs_patch_workspace.go`, `threat_detection_checkout.go`, and others.

This produced three problems:

- `CheckoutManager` also renders job steps and credentials, so asking it for a repository or path coupled readers to job preparation.
- Current-path, current-repository, and root rules existed in more than one place, and could disagree.
- Wiki names were normalized by separate code paths (`wikiRepository` and inline checks).

The following must not change:

- Step rendering, custom checkout detection, Go version selection, and where patches are published (non-goals of the issue).
- Trial and development jobs keep their existing root-replacement decisions. The compiler still makes that choice.
- A skipped default checkout still allows an explicitly configured current or external target.

Drafted by the Design Decision Gate from PR and linked-issue evidence. The author should confirm the rationale and alternatives.

## Decision

Make `pkg/workflow/feature/checkout` the single source of workspace answers, computed from the merged checkout result:

- `Merged.Default()` returns the selected workspace override, which may be nil. It is not necessarily the current checkout.
- `Merged.Workspace()` returns `Workspace{HasCurrent, CurrentPath, CurrentRepository, RootRepository, HasExternalRoot}`. The first `current: true` entry sets the current repository and path. The last external root in step order sets the root repository. A `./src` current checkout selects `src` without replacing the root. An external checkout at `.` replaces the root.
- `Target.RepositoryName()` is the only place that adds the `.wiki` suffix, and it adds exactly one.
- Readers use these answers: git configuration steps, LSP MCP mount and validation, patch workspace injection, checkout mapping for safe outputs, threat detection, GitHub App owner derivation, the notify conclusion helper, and sample replay.
- `CheckoutManager` keeps step and credential preparation for each job. Its getters delegate to the merged result.
- The `wikiRepository` helper and `effectiveRootCheckoutRepository` are removed. `runtimeRootCandidates` becomes a function over `checkout.Merged`.
- The guard that limits patch workspace injection to `create_pull_request` and `push_to_pull_request_branch` moves from `injectCurrentCheckoutPatchWorkspacePath` into its caller `injectCheckoutMapping`. Behavior is unchanged.

## Alternatives Considered

1. **Keep the `CheckoutManager` getters as the reader API.** Each reader keeps building a manager. This is the status quo. It was rejected because the manager also prepares job steps and credentials, so readers prepare steps just to find a repository.
2. **Add a separate workspace helper in `pkg/workflow` that re-implements the rules.** This would give readers their own answers. It was rejected because it creates a second set of workspace rules, which the issue's acceptance criteria forbid.
3. **Move the workspace answers into the checkout package (chosen).** The rules sit next to the merge they depend on, and readers take the answers without preparing steps. Trial and development root decisions stay in the compiler.

## Consequences

**Positive**

- One definition of default, current, and external-root selection. `TestWorkspace` in `feature/checkout/merge_test.go` covers absent selections, `./src` current checkouts, root replacement, and wiki names with exactly one `.wiki` suffix.
- Readers no longer prepare checkout steps to locate a repository, and wiki naming has one implementation.
- Git configuration, LSP MCP, and patch preparation agree on the same current repository and path.

**Negative**

- Readers now depend on the merge semantics in `feature/checkout`, so a change to `Merge` affects every reader at once.
- Several readers call `Merge()` independently. Merging runs once per question per compile instead of once per job. This is not cached.
- Trial and development root handling still lives in the compiler, so readers must check trial mode separately from the shared answer.
- The refactor touches about 24 files, which increases review effort and merge-conflict risk.
