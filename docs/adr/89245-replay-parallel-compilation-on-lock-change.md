# ADR-89245: Replay Parallel Compilation Only When a Read Lock Changes

**Date**: 2026-12-16
**Status**: Draft
**Deciders**: rabeckett (PR author)
**Linked issue**: [#89242](https://github.com/github/gh-aw/issues/89242)
**Related**: [ADR-89220](89220-preserve-serial-lint-order-during-parallel-compilation.md)

---

### Context

Parallel directory compilation (`--workers N`) compiles workflows speculatively against a shared snapshot. During ordered emission, a worker's result can be stale if an earlier workflow wrote a lock file that the worker read. Such results must be replayed so the output matches serial compilation (`--workers 1`).

Before this change, the replay decision used a single boolean (`workflowReadRecorder.read`). Any cross-workflow lookup set it, including sibling Markdown reads during work-queue worker discovery and runtime imports. Any earlier lock write then triggered a replay of every worker that had set the flag. This had two problems:

- **Missed replays**: lock references that differ only in case (for example `.LOCK.YML`) or that reach the same file through a hard link were not matched, so output could diverge from serial compilation.
- **Unnecessary replays**: workflows that only read sibling Markdown, or unchanged or later-sorting locks, were recompiled whenever an unrelated lock changed.

Issue #89242 requires that a replay happen only when a read lock matches a changed lock by normalized path or file identity, and that the existing symlink-alias fallback remain.

### Decision

Track lock-file dependencies at the granularity of individual lock files:

1. **Record lock reads.** `workflowReadRecorder` records each local `.lock.yml` path it attempts to read, using case-insensitive suffix matching. This includes missing lock targets, the `.yml` and `.yaml` candidates when the lock is missing, and each hop of a symlink chain. An unresolvable chain (including a cycle) marks the read as unresolved, which forces replay.
2. **Ignore Markdown-only reads.** Sibling Markdown reads during work-queue worker discovery no longer count as lock dependencies. `ReadOtherWorkflow` reports only attempted lock reads or unresolved chains.
3. **Record actual lock writes.** `LockChanges` records every lock actually written during ordered emission, including writes made by replayed workflows, using `CompileResult.LockFileChanged`. A write through a symlink sets a conservative `changedAlias` flag that forces replay of later readers.
4. **Decide replay by dependency match.** `RequiresReplay` replays a later workflow when any recorded read lock path matches a written lock path after cleaning, or shares file identity with a written lock (`os.SameFile`, which catches hard-linked aliases).

Compilation order and diagnostic (`.invalid.yml`) files are unchanged.

### Alternatives Considered

1. **Keep the boolean read flag and replay on any earlier lock write.** This is the simplest option and preserves parity, but it recompiles workflows that do not depend on the changed lock. The issue asks to avoid that work.
2. **Match lock paths by normalized string only.** This avoids `os.Stat` calls, but it misses hard-linked aliases, which the issue lists as an acceptance case, so parity with serial compilation would still fail.
3. **Build a static topological dependency graph and reorder compilation before dispatch.** This is the most invasive option, and the issue lists it as a non-goal because it changes scheduling.

### Consequences

**Positive:**

- Mixed-case lock references, hard-linked lock aliases, and transitive chains are expected to match `--workers 1`. New cases in `compile_parallel_test.go` cover these.
- Workflows that read only sibling Markdown, or unchanged or later locks, are no longer recompiled when an unrelated lock changes (`TestCompileParallelSkipsUnrelatedLockChanges`).

**Negative:**

- Replay checks add filesystem work: one `os.Stat` per read lock candidate, plus one `os.Lstat` per written lock. In the worst case the match is O(reads × writes).
- A write through a symlink still forces replay of all later readers, so that case stays coarse.
- Hard-link detection depends on `os.SameFile` semantics. Behavior on non-POSIX filesystems is unverified.
- `ReadOtherWorkflow` changes meaning from "any cross-workflow read" to "attempted lock read". Callers that relied on the old meaning must be checked.
