# ADR-89244: Allow Cached Advisory Lookups During Cold Fetches

**Date**: 2026-12-16
**Status**: Draft
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89243](https://github.com/github/gh-aw/issues/89243)

---

### Context

Under `--validate`, parallel compilation workers look up GitHub Security Advisories for each action they reference through a shared `ActionAdvisoryChecker` (`pkg/workflow/action_advisories.go`). Before this PR, `prefetch` and `lookup` held the checker's single `mu` mutex across the batched GraphQL call (`c.batch`) and the per-repository REST call (`c.fetch`). A worker that needed advisories therefore waited behind any in-flight network request, even when every action it referenced was already cached. Issue #89243 reports this stall.

The forces are:

- Cached results (`results`, `packages`) and circuit-breaker state (`batch`, `unavailable`, `reported`) must stay consistent under concurrent workers.
- Overlapping workflows that need the same cold package must still share one fetch.
- An advisory outage must still trip the fail-once breaker and emit at most one "Skipped GitHub Security Advisory checks" warning, in accepted workflow order.
- Serial and parallel `--validate` output must stay identical when lookups are healthy or consistently offline.

The issue's non-goals are preserved: advisory version-range matching, recommended-version selection, batched-to-REST fallback behavior, and the documented exception for partial mid-batch outages.

### Decision

Split the checker's locking into two mutexes with separate roles:

- `mu` guards state only: cached results, batched packages, the batch fetcher, `unavailable`, and `reported`. It is never held during network I/O.
- `fetchMu` serializes cold network requests across both the batched GraphQL path and the per-repository REST path.

Lookups follow a check, fetch, store pattern:

1. `pendingPackages` (batch prefetch) and `cachedLookup` (per-repository lookup) read state under `mu` and return at once on a cache hit or a tripped breaker.
2. On a miss, the caller takes `fetchMu`, re-checks state because another workflow may have filled the cache or disabled GraphQL while it waited, then makes the network call without holding `mu`.
3. The result is written back under `mu`.

The lock order is always `fetchMu` before `mu`. `pendingPackages` and `cachedLookup` release `mu` before `fetchMu` is acquired, so no goroutine waits on `fetchMu` while holding `mu`.

Tests cover both the GraphQL and REST fallback modes. A warm-cache lookup completes while a cold lookup for an unrelated repository is blocked in flight. Two overlapping workflows that need the same cold package produce one fetch. The compile parity test uses an offline checker and asserts exactly one advisory-skip warning.

### Alternatives Considered

1. **Release `mu` during the fetch and let cold fetches run concurrently.** This is the smallest change and would unblock cached lookups. It is rejected because overlapping workflows needing the same cold package would each fetch it, which violates the issue's requirement against duplicate fetches. Outage warnings could also race on the fail-once breaker.
2. **Per-package in-flight tracking (singleflight style).** Each cold package would get a pending entry that later callers wait on, so only identical lookups block and unrelated cold fetches run in parallel. This would give better throughput during slow outages. It is not chosen here because it would merge pending-entry bookkeeping with the batched GraphQL prefetch and REST fallback state. That is a larger change than the issue's acceptance criteria need (inferred from the diff; no discussion is linked).
3. **Use `sync.RWMutex`.** A read lock for cache hits does not help while a writer holds the write lock during a network call, because readers still block.

### Consequences

Positive:

- Cached advisory lookups complete immediately, including while a cold lookup for another repository is in flight. This removes the parallel `--validate` stall in #89243.
- Overlapping workflows share one cold fetch through the re-check under `fetchMu`.
- The fail-once breaker and single outage warning keep their existing behavior. The outage path still records `unavailable` once.

Negative:

- All cold requests are now serialized behind `fetchMu`, so a slow cold lookup delays other cold lookups, including unrelated ones. Only cache hits are unblocked.
- Two mutexes with a required lock order (`fetchMu` before `mu`) add maintenance risk. A future change that reverses the order would deadlock.
- The concurrency test bounds the cached-lookup wait at two seconds. Under heavy CI load this timing bound could be flaky.
