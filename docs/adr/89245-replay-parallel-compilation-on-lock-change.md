# ADR-89245: Replay Parallel Compilation Only When a Read Lock Changes

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Linked issue**: [#89242](https://github.com/github/gh-aw/issues/89242)\
**Related**: [ADR-89220](89220-preserve-serial-lint-order-during-parallel-compilation.md)

---

### Context

Directory workers finish before the compiler writes locks in filename order. A worker can therefore see a stale or missing lock that serial compilation would have updated first.

Previously, any earlier lock change could cause the compiler to repeat work just because a worker inspected sibling Markdown. Yet a runtime import through a mixed-case or plain-named alias could miss the change entirely.

### Decision

Keep the existing order. Record attempted local reads, including missing targets, imported files, symlink hops and any safe-update baseline read from disk. Recognize lock suffixes without regard to case. Ordinary Markdown is not a lock dependency, but its path can identify a hard link to a lock.

Use the writer's change signal for both accepted workers and serial replays, even when validation after the write fails. If A changes and B recompiles because it read A, a change to B's lock must also reach C.

Compare each read with earlier writes by path or file identity. Check identity after emission so a previously missing target can now match. Preserve the original path for filesystem traversal: cleaning `..` before following a directory symlink can select a different file. A write through a symlink still causes conservative replay of all later eligible workflows. Diagnostic files do not trigger replay.

### Alternatives Considered

1. **Replay every reader after any write.** This repeats unrelated work without identifying which inputs changed.
2. **Compare only lock filenames.** This misses hard links, including aliases with no lock suffix.
3. **Reorder workflows by dependency.** That would change what a workflow sees when its target sorts later than it does.

### Consequences

Unchanged and later-sorting locks no longer cause replay after an unrelated write. When no locks change, no identity comparisons are needed. Otherwise the compiler inspects each written lock once and, in the worst case, compares each read against all previous writes. An unresolved symlink chain or an unexpected filesystem inspection error favors replay over accepting a possibly stale result.

Drafted by the Design Decision Gate and reviewed by the PR author.
