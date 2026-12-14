# Resolve built-in tool policy once in the typed tools model

- **Status:** Draft
- **Deciders:** rabeckett (PR author); draft generated from PR evidence, pending author review
- **Date:** 2026-12-14
- **PR:** [#88375](https://github.com/github/gh-aw/pull/88375)
- **Issue:** [#88367](https://github.com/github/gh-aw/issues/88367)

## Context

Issue #88367 describes a compiler that keeps two representations of built-in tool policy on `WorkflowData`: the untyped raw map (`Tools`) and the typed model (`ParsedTools`). Converting the typed model back to a map could return the cached raw copy, so the two copies could drift.

Before this PR:

- Dry-run mode had to downgrade `github` to read-only in both the raw map and the typed struct (`pkg/workflow/compiler_development.go`). Downstream readers (engine arguments and gateway setup) read different copies.
- Default resolution (`applyDefaultTools` in `pkg/workflow/tools.go`) and several validators inspected the raw map with `bool`, `[]any`, and `map[string]any` type assertions. Other checks used the typed struct, so the two paths could disagree.

Forces and constraints:

- Built-in policy with security effects (GitHub read-only, explicit `false` disablement, bash allowlists) needs one owner.
- Custom `mcp-servers` entries that share a name with a built-in (for example `edit` or `playwright`) must keep their own settings and must not inherit built-in behavior.
- Author-facing `tools:` and `mcp-servers:` syntax and import merge semantics must not change. The raw `Tools` field stays for now (issue non-goal).
- The repository's workflows must recompile with no lock-file changes, and Wasm golden tests must pass. The PR body reports both as passing; this draft did not re-run them.

## Decision

1. **Single owner.** `ToolsConfig` (`NewTools`) is the authoritative representation of built-in tool policy. `WorkflowData.effectiveTools()` returns `ParsedTools` when set and otherwise builds it from `Tools`.
2. **Defaults run once on the typed model.** `ToolsConfig.applyDefaults(outputs, sandbox)` sets the default GitHub read-only config, sandbox `edit` and `bash` defaults, git-command bash allowlists, and disabled-tool tracking. It is idempotent through `defaultsApplied`.
3. **Explicit disablement is tracked once.** The typed `disabled` set is copied into `ExplicitlyDisabledTools`. `github: false` and `bash: false` survive repeated default passes.
4. **Dry-run patches one place.** Dry-run sets `GitHub.ReadOnly = true` on the effective typed model, then derives `Tools` from `ToMap()`.
5. **Validators take the typed model.** `validateBashCommandAllowlistSupport`, `validateWebSearchSupport`, `validateCLIProxyBashCompatibility`, and the Playwright validator take `*Tools` or `ParsedTools` and use helpers such as `bashRefused()`, `restricted()`, and `isDisabled()`.
6. **Custom servers stay separate.** Custom servers are not part of the built-in typed policy. Runtime detection's MCP scan logs over `tools.Custom`, and a test covers a custom `playwright` server that adds no host runtimes.
7. **Compatibility view.** `WorkflowData.Tools` is still populated, from `ParsedTools.ToMap()`. Removing the raw field is deferred.

## Alternatives Considered

The alternatives below are inferred from the diff and issue #88367. They were not documented by the author, so the author should confirm or correct them.

1. **Keep both representations and patch both (status quo).** Rejected. Each new built-in rule must update two copies, and dry-run must patch both. This is the drift the issue describes.
2. **Keep the raw map as the owner and re-parse it on each read.** Rejected. Built-in policy would stay as untyped `any` values, every reader would re-parse and re-validate, and defaults would keep mutating the map in place.
3. **Add a separate policy object beside `ToolsConfig`.** Rejected for this PR. It would add a third representation to reconcile rather than remove one. It could still be revisited later.

## Consequences

**Positive**

- One structure owns built-in tool state: absent, explicitly disabled, defaulted, explicitly configured, and dry-run read-only. Dry-run and downstream readers see the same GitHub configuration.
- Validators use typed fields instead of repeated `map[string]any` type assertions. This removes inconsistent branches, such as the Playwright mode and browser checks.
- Repeated default passes are safe, and explicit disablement carries across passes.

**Negative**

- `ToMap()` now derives the compatibility view. Any reader that still uses `WorkflowData.Tools` gets a rebuilt map, so its output must match the old map. Coverage for that is the new tests and the repository recompile.
- Two representations still exist until the raw field is retired, so drift is reduced but not eliminated.
- The change is broad: `pkg/workflow/tools.go` alone has about 330 changed lines, and test fixtures use a shim (`applyDefaultTools`) to keep the YAML-shaped inputs.
- Custom servers that shadow built-in names must stay separate. A mistake here could change which server runs. `TestEffectiveToolsPreserveShadowingServers` covers this case.
