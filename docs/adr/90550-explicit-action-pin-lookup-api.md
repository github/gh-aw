# Give action pin lookups an explicit API

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90550](https://github.com/github/gh-aw/pull/90550)
- **Issue:** [#90548](https://github.com/github/gh-aw/issues/90548)

## Context

Compiler code reached into the action pin cache and resolver through private
fields and methods. The PR diff shows several examples: `getEntry` calls from
`safe_outputs_actions.go`, a direct read of `shared.cache` in
`central_slash_command_workflow.go`, and direct assignments to `offline` and
`lookup` in tests and compiler setup.

Advisory lookups add a second constraint. The compiler reports one
"Skipped GitHub Security Advisory checks" warning per run. A speculative lookup
from `lint` must not consume that warning, or a later compile would stay silent.
A discarded compile attempt must also not mark a pin as used, or an unused pin
could survive pruning.

Issue #90548 asks for explicit operations for reading and clearing the shared
cache, building host-bound or offline resolvers, selecting frozen pins for a
batch, and recording pin usage per attempt. It also requires no change to
resolution, advisory, forced-refresh, or cache-file behavior.

## Decision

Expose the pin cache and resolver through named operations in `pkg/workflow`,
and stop code outside the lookup files from touching private state.

- **Constructors:** `NewActionResolverForHost` binds the request's default GitHub
  host, including an explicit empty default for public GitHub.
  `NewOfflineActionResolver` limits resolution to cached and embedded pins.
- **Accessors and batch control:** `ActionResolver.Cache()`,
  `ActionCache.GetEntry`, `ActionCache.ClearEntries` for forced refresh, and
  `FreezePinView` / `UnfreezePinView` around a batch.
- **Per-attempt usage:** `ActionPinUsage` travels through
  `WithActionPinUsage`, is recorded with `MarkCacheKeyForContext`, and is merged
  with `MergeActionUsage` only when the attempt is accepted.
- **Advisory lookup split:** `ActionAdvisoryChecker.LookupIndex` looks up
  advisories without consuming the warning. `Index` and `AcceptWarning` consume
  the once-per-run warning for accepted results. A failed speculative lookup
  still stops further network requests.

Tests that replace the lookup function use the test-only helper
`setLookupForTest` instead of assigning the private field.

## Alternatives Considered

- **Keep private access and rely on same-package tests.** This is the current
  state the issue describes. It leaves the speculative-versus-accepted
  distinction implicit at each call site, which is the source of the warning
  problem.
- **Move the lookup code into its own package.** This is the likely end state,
  but the issue places file moves out of scope. The resolver depends on
  compiler-owned cache and host state, so a move needs a separate design.

## Consequences

Positive:

- Compiler code outside the lookup files no longer depends on private cache or
  resolver state, so the lookup code can move later without touching every
  caller.
- Lint advisory lookups no longer change which warnings compilation reports.
- Discarded attempts still do not mark pins as used, because usage is recorded
  per attempt and merged only on acceptance.

Negative:

- Several helpers become exported from `pkg/workflow`, including
  `ActionYAMLFile`, `ExtractSHAFromPinnedRef`, `MatchesVersionComparison`,
  `SetActionMetadata`, and `PruneExceptPrefixes`. They join the package surface
  and must be kept stable or removed deliberately.
- Callers must choose between `Index` and `LookupIndex`. The wrong choice either
  hides a warning or consumes one that lint should not consume.
- Frozen-pin resolution adds the `FrozenPinResolver` wrapper, which makes the
  resolution path one level more indirect.

Not verified by this draft: the PR body reports that lock files, cached pins, and
raw compiler fixtures match `main` byte for byte, and that tests pass. This draft
did not rerun them, and it did not verify the WASM build criterion from the issue.
