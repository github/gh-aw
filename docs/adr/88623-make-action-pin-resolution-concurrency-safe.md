# Make action pin resolution safe for concurrent compilation

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88623](https://github.com/github/gh-aw/pull/88623)
- **Issue:** [#88596](https://github.com/github/gh-aw/issues/88596)

## Context

The action pin cache (`ActionCache`) and action resolver (`ActionResolver`) in `pkg/workflow` assume single-threaded use. Issue #88596 lists the failure modes that block parallel compilation of a workflow directory:

- Concurrent reads, writes, and index rebuilds on the cache can crash with concurrent map access.
- Safe-output action metadata (inputs and description) was written in separate cache calls, so a reader could see inputs before the matching description.
- Two workflows that request the same uncached `owner/repo@version` each query GitHub independently.
- Compiler-generated steps without an explicit version pick the newest cached version for a repository, and advisory checks infer a version from a SHA. Under concurrency, an explicit version that another workflow resolves mid-batch can change the SHA or advisory result for a workflow, depending on timing.

Constraints:

- This change does not parallelize the compile command and does not change CLI behavior.
- The `actions-lock.json` format and orphan-pruning rules do not change.
- The sequential compiler must continue to recompile the repository workflows without lock-file drift.

## Decision

1. **Synchronize the cache.** `ActionCache` holds a `sync.RWMutex`. Methods that read or write `Entries`, `ContainerPins`, or the newest-entry index take the lock. The exported maps remain accessible, and direct access is valid only with exclusive ownership. Force refresh clears entries through `clearEntries` instead of reassigning the map.
2. **Publish metadata as one record.** `setActionMetadata` writes the SHA, inputs, and description in one locked update. A late fetch cannot replace a newer pin. Unmapped nested metadata uses the action path and resolved commit as its key, so it cannot become a floating nested pin. Used metadata keys participate in the existing pruning rules.
3. **Share resolution work.** `ActionResolver` wraps resolution in a `singleflight.Group` keyed by `repo@version`, so concurrent misses for one key produce one lookup. A mutex guards used keys, failures, and successful upstream results. Live exact pins take precedence; if saving removes a resolved alias, reusing it restores the live entry for pruning. The successful lookup memo resets between watch batches. Lookups for different keys run in parallel.
4. **Freeze the implicit view per batch.** `FreezePinView()` copies `Entries` into a pre-batch view. Implicit selection (`FindAnyEntryForRepo`, `FindNewestEntryForRepo`, and the SHA-to-version lookups used by advisory checks) reads that view. `resolveCachedActionPin` wraps the second resolution in `frozenPinResolver`, so it uses the same snapshot and then the embedded pin fallback. Exact `repo@version` lookups, writes, and `Save` use the live cache. A new batch starts when `FreezePinView()` is called again.
5. **Key GHES overrides by commit.** When a GHES compatibility override applies to an unmapped action, its metadata is fetched and cached under the override commit, not under the requested tag. Advisory checks verify the override version against the compiler's built-in compatibility pin.

## Alternatives Considered

- **One compiler-wide lock around resolution.** Rejected. It removes the data races, but it serializes every network lookup. The issue requires unrelated actions to resolve concurrently, and per-key sharing through `singleflight` gives the one-lookup-per-key guarantee without that cost.
- **Keep live reads and rely on deterministic tie-breaking.** Rejected. Sorting does not help when the set of visible keys changes mid-batch. The issue's example shows the same workflow emitting `v8` or `v9` depending on timing. The frozen pre-batch view keeps implicit results fixed for the whole batch.
- **Give each workflow a private cache copy and merge at the end.** Rejected. Private copies would make exact lookups stale and would repeat upstream queries for the same version in different workflows, which breaks the one-lookup-per-key requirement.

## Consequences

Positive:

- Cache and resolver state are protected by locks. The PR's new concurrency tests cover parallel metadata writes, frozen-view selection, and concurrent misses, and the PR reports that focused race tests pass.
- Concurrent misses for the same `owner/repo@version` trigger one upstream lookup, and failed lookups are remembered for the batch.
- Compiler-generated and advisory pin selection is the same throughout a batch, regardless of which workflow resolves a newer explicit version first.
- Metadata is published as one record, and a late metadata fetch cannot overwrite a newer pin.

Negative:

- The cache now has two views. Any new implicit lookup must go through `pinEntriesLocked`. A lookup that reads `Entries` directly sees live data and becomes order-dependent again.
- The worker follow-up will call `FreezePinView()` before each parallel batch. The sequential compiler does not call it, so implicit selection stays live there. On a cache with a frozen view, that view persists until the next freeze.
- The exported maps remain writable, so the single-owner rule depends on documentation and review rather than on the type system.
- The `lookup` field is a test seam in a production struct.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
