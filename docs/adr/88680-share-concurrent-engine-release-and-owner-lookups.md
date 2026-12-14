# Share concurrent engine release checks and owner-type lookups

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88680](https://github.com/github/gh-aw/pull/88680)
- **Issue:** [#88671](https://github.com/github/gh-aw/issues/88671)

## Context

Two compile-time metadata lookups make external GitHub API calls and are reached from the compiler's validation paths:

- **Engine release cooldown** (`pkg/workflow/engine_release_cooldown.go`). Each workflow with an engine version check asks for the publication time of that release. The cache previously checked for an entry, released its lock, fetched, and then stored the result. Under concurrent checks on a cold cache, identical requests for the same release could all go upstream. Unauthenticated GitHub release lookups share a 60 requests/hour IP limit, and nearly every workflow checks the same default engine version.
- **Repository owner type** (`pkg/workflow/permissions_compiler_validator.go`). The compiler cached `GET /users/{owner}` results in a plain `map[string]string` on each `Compiler`. The field comment said the cache was not goroutine-safe because the compiler ran sequentially.

Issue #88671 asks for both paths to be safe under concurrent workers, so a later change can parallelize compilation without multiplying API calls or racing on the map. The issue sets these non-goals: no change to cooldown policy, cache TTL, or owner-type fail-safe defaults, and no parallel compilation or spinner changes in this work.

PR evidence: six Go files changed, with 197 added lines in `pkg/workflow/`. The PR adds tests for concurrent owner lookups, for concurrent release checks that must share one fetch, and for independent cancellation. The PR does not change `go.mod`; `golang.org/x/sync` is already a direct requirement.

## Decision

1. **Deduplicate engine release lookups per `endpoint@version`.** `engineReleaseCache` gains a `singleflight.Group`. Concurrent checks for the same release share one in-flight fetch and its result. Checks for a different release do not wait on that fetch.
2. **Keep cache results and TTL unchanged.** The fetched result, including failures, is stored with the existing five-minute TTL. Only a canceled leader leaves the cache unfilled. Its waiters retry with their own context and do not receive the cancellation.
3. **Make the owner-type cache a shared, synchronized object.** `Compiler.ownerTypeCache` becomes `*ownerTypeCache`, which holds a `sync.Mutex` and the `entries` map. `NewCompiler` creates it, and copies of the compiler share the pointer. The lock is held across the `gh api /users/{owner}` call, so concurrent misses for an owner make one request. A failed lookup is cached as `""`, which preserves the fail-safe behavior.

## Alternatives Considered

1. **Hold the existing release-cache mutex across the network fetch.** This is the simplest change, but it serializes lookups for unrelated releases. The PR's `TestEngineReleaseCooldownCacheDoesNotSerializeLookups` test is written to catch this case.
2. **Build a hand-rolled per-key in-flight map with channels.** This would avoid a dependency, but it reimplements deduplication and cancellation handling that `singleflight` already provides. `golang.org/x/sync` is already a direct dependency, so the extra cost is small.
3. **Use a per-owner lock or a lock-free cache for owner types.** A per-owner lock would let different owners resolve in parallel. The PR does not do this because a batch normally has one owner, and a single mutex is easier to verify. The trade-off is listed under Consequences.
4. **Parallelize compilation in the same change.** This is outside issue #88671, and it would make the concurrency risks harder to review. It stays a follow-up that depends on this change.

## Consequences

**Positive**

- With a cold cache, N concurrent checks for the same engine release make one upstream request. This reduces the risk of hitting the 60 requests/hour unauthenticated limit during batch compilation.
- An unrelated engine release is not blocked by an in-flight fetch for a different release.
- Owner-type reads and writes are synchronized. Concurrent misses for an owner make one `gh api` call, and fail-safe results are cached just like successful ones.
- A canceled compile does not write an unfilled or canceled result into the shared release cache.

**Negative**

- The owner-type mutex is held across a `gh api` call. Lookups for different owners in the same compiler therefore run one at a time. This is acceptable only while batches normally have one owner. It would become a bottleneck if parallel compilation mixes owners.
- If a leader is canceled, its waiters start a new fetch. A canceled leader can therefore cause one extra upstream request.
- `Compiler` values built as struct literals, rather than through `NewCompiler`, have a nil `ownerTypeCache`. Calling `repositoryOwnerIsIndividualUser` on such a value panics at `cache.mu.Lock()`. The previous map field also panicked on the first write, so this is a change in failure timing rather than a new failure mode. The PR's `NewCompiler` test covers only the constructor path.
- The change depends on the `singleflight` semantics documented in `golang.org/x/sync`. Correctness relies on the cache-filling function returning the same metadata to all waiters.

**Not verified from PR evidence**

- Whether the race-detector and repository-level compile checks named in issue #88671 pass for this branch. This draft is based on the diff and linked issue text only.
