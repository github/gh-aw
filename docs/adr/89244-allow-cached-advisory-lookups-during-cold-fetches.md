# ADR-89244: Allow Cached Advisory Lookups During Cold Fetches

**Date**: 2026-12-16
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89243](https://github.com/github/gh-aw/issues/89243)

---

### Context

Parallel `--validate` workers share an `ActionAdvisoryChecker`. Both batched GraphQL requests and per-repository REST requests held the cache mutex during network I/O. A slow request for one action blocked even workflows whose actions were all cached.

Workflows can request overlapping sets of packages. For example, one may need A and B while another needs B and C. They should fetch B only once, including when GraphQL fails and the checker falls back to REST. A connectivity failure must stop new requests without letting a discarded worker consume the warning.

### Decision

Keep the mutex for cache and outage state. Use a single shared gate for cold requests across both APIs.

1. Check the cache and outage state under the mutex. Release it before waiting for the gate. Cache hits never enter the gate.
2. After entering, recheck what is still missing and whether requests are still allowed. Fetch only what remains, without holding the mutex.
3. Publish results, including any partial batch and fallback or outage state, under the mutex before releasing the gate.

The gate is a one-slot channel. Unlike a mutex wait, a channel wait is observable by `testing/synctest`, so the regression test can hold the first request open until the overlapping worker is waiting and the cached lookup has finished.

### Alternatives Considered

1. **Release the mutex without coordinating misses.** Two workers could fetch B concurrently or start more requests before the first failure disables lookups.
2. **Coalesce identical batches or individual packages.** The two batches above are different. Tracking individual packages would also need to coordinate partial GraphQL results, repository-wide REST fallback and the shared outage state.

### Consequences

Cached lookups no longer wait for the network. Cold requests still run one at a time, even for unrelated actions. No caller may wait for the gate while holding the cache mutex, because the active request needs that mutex to publish its result.

Healthy and consistently offline validation retain serial output, including at most one outage warning in accepted workflow order. The existing exception for partial mid-batch outages remains. Advisory matching and version recommendations are unchanged.

---

Reviewed by the PR author.
