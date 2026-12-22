# ADR-91313: Preserve parallel step syntax and whole-expression env in custom steps

- **Status**: Draft
- **Date**: 2026-12-21
- **Pull Request**: #91313
- **Linked Issue**: #91278

## Context

GitHub Actions supports background and parallel step syntax: `background: true`, `wait:`, bare `wait-all:`, `cancel:`, and `parallel:` groups. It also accepts a step `env:` written as a whole expression such as `${{ fromJSON(...) }}`.

Custom steps in gh-aw were converted to typed steps and back to YAML. That round trip dropped the background-step keys and the expression form of `env`, so a step marked `background: true` silently ran in the foreground (reported in #91278). A `parallel:` or `wait:` step failed compilation instead. Forces in play:

- Users need the shipped syntax to survive into the generated lock file.
- The ordinary workflow parser and its upstream conformance schema are deliberately left unchanged. The upstream parser keeps background-step syntax behind a feature flag that is off by default.
- Sandboxed run steps and steps that need integrity-proxy routing rely on compiler-injected environment variables and must stay sequential.
- SHA pinning and lint checks must cover actions nested inside `parallel` groups, not only top-level steps.

## Decision

1. Keep `background`, `wait`, `wait-all`, `cancel`, and `parallel` on custom steps through the typed step model and into the generated lock file.
2. Validate these forms through the cache-mode validation path (`ValidateWorkflowWithCacheMode`), which allows the background-step keys. The ordinary parser continues to reject them, because `allowBackgroundSteps` stays `false` by default.
3. Accept step `env:` as either a mapping or one whole `${{ ... }}` expression. Sandboxed run steps and steps requiring integrity-proxy routing require a mapping and remain sequential.
4. Apply the same action pinning and lint traversal to actions inside `parallel` groups. Preserve authored checkout credentials in custom step sections; the existing `steps` warning and strict-mode error remain in force, including for nested checkouts.
5. Reject invalid combinations at the source with specific errors. Examples: more than one step kind on one step, an empty `wait` or `cancel` target, an empty `parallel` list, or background steps combined with sandboxing.
6. Preserve whole-expression `timeout-minutes` values. Reject mixed-expression `env` values and reject `env.*` interpolation from `run` when the step's environment is opaque.
7. Treat opaque environments as taint sources in lint and secret-leak analysis. When integrity guards are configured, reject opaque step environments because the compiler cannot determine whether they supply `GH_TOKEN` for proxy routing.
8. Recurse through parallel children for checkout credential enforcement, credential-leaking action detection, post-step restrictions, template-injection checks, condition checks, taint analysis, scanner identities, and nested action pinning. Parallel sibling taint scopes are analyzed independently and merged only after the group.
9. Keep checkouts sequential with respect to compiler-managed setup: background checkout requires an ID and a later matching `wait` or `wait-all`; checkout insertion helpers use the group or synchronization boundary. Do not add or remove `persist-credentials` in authored custom step sections; custom-job checkout defaulting remains separate.
10. Keep generated checkout selection, workspace capture, and detection owned by `agentCheckouts`. Inspect authored custom checkouts separately: the first checkout determines root `go.mod` availability at runtime setup, including boolean or quoted non-cone sparse-checkout inputs. Use the default Go version when a checkout is inside a parallel group or another checkout runs before the first background checkout's wait. A later synchronous checkout cannot move restoration ahead of pending checkout work.
11. Preserve typed runtime installation metadata when inserting setup steps. Detect credential-leaking actions across all five pre-agent sections using typed execution steps, including parallel children, and propagate pin-resolution errors. Merged agent-job checks use the shared `AgentJobSteps()` reader, with section exclusions owned by callers; declaration policies use `AgentStepSections()`.
12. Retain the shared action-version selection for compiler-added and unversioned actions, including nested parallel children. Explicit authored versions and pin mappings keep their existing semantics and top-level pin failures keep their diagnostic prefix.
13. Place job hooks through the compiler's checked step slots, including the agent setup and routing slots. Apply strict secret and shell checks to authored agent hooks and imported step sections before rewriting, recursively checking parallel children on supported execution surfaces. Unsupported parallel hooks still fail at source.
14. Keep storage permissions derived from the steps included in each job. Runtime and workspace setup returns the generated drive restore access alongside the effective custom steps and propagates custom-step emission errors without continuing compilation. Detect authored drive actions recursively in parallel groups so nested writers retain explicitly declared custom-job permissions or receive the existing missing-permission warning; authored actions do not request generated grants.

## Alternatives Considered

1. **Pass custom steps through as raw YAML maps, skipping the typed model.** This keeps every key, but it bypasses the typed path that drives action pinning and lint. Actions nested in `parallel` groups could then ship unpinned. Not chosen.
2. **Reject the new keys with a compile-time error.** This is simple and fail-closed, but it blocks syntax that GitHub Actions has already shipped. Users would have to bypass gh-aw for those workflows. Not chosen as the end state.
3. **Enable background-step syntax in the ordinary parser by default.** This would match a future upstream default, but it changes parser conformance for every workflow. Not chosen. The change is confined to the cache-mode validation path.

## Consequences

**Positive**

- Custom steps that use parallel syntax compile as written. Background steps no longer silently run in the foreground.
- Action pinning and lint checks now cover nested `uses:` steps, closing a gap where they could bypass checks.
- Whole-expression `env:` works for ordinary steps.
- Sequential post-step checkouts retain their authored credential behavior, so later Git commands continue to receive checkout credentials unless the workflow explicitly disables them.
- Expression-valued timeouts and environments survive conversion without weakening validation; opaque environments retain conservative taint sources by flattening expression references into analyzer bindings.
- Nested safety checks report source paths beneath `parallel` groups. Positional lookup paths preserve dotted job IDs; stable scanner identities exclude numeric positions so unrelated insertions do not change finding identity.

**Negative**

- The cache-mode schema diverges from the pinned upstream schema. It must be revisited once upstream enables the flag (tracked upstream in actions/languageservices#393, as cited in #91278).
- The additional traversal and validation add maintenance surface to compiler, lint, and schema code.
- Sandboxed steps remain sequential. `env.*` references from `run` are rejected when `env` is opaque, and integrity-guarded workflows must use an environment mapping so the compiler can route `GH_TOKEN`.
- Background checkouts require an explicit synchronization boundary; agent-job checkout credential validation applies equally to nested steps.
- Windows POSIX run steps must use an environment mapping so the WSL wrapper can forward explicit variable names. Native Windows shells and action steps retain whole-expression environments. Activation hooks, safe jobs, and other sequential-only execution surfaces continue to reject parallel syntax at source.
