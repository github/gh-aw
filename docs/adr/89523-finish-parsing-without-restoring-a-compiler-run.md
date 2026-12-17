# Finish parsing without restoring a compiler run

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89523](https://github.com/github/gh-aw/pull/89523)
- **Issue:** [#89517](https://github.com/github/gh-aw/issues/89517)

## Context

An editor can parse a document, encounter a missing import in another file,
then compile the first document. Previously, even a parse that failed made
the source the compiler's current workflow. A validation callback could see
that temporary state, and every exit had to clear it.

## Decision

Give each parse a resolver with the source's path, settings and step expansion
state. File and string validation keep their separate rules. Editable documents
use the string path without changing the caller's document. Only compilation
creates jobs, continuing from the number of sandboxed steps already resolved.

The host owns the shared action cache. Nested engine inspection uses the
active import request even if a callback changes the default for later calls.
On success or failure the host accepts notices and combines direct reads with
the import cache's observations so a worker can replay a stale attempt.

This supersedes the parse reset described in
[ADR-87428](./87428-use-one-per-workflow-reset-path.md) and the parse-side
recorder lifecycle in
[ADR-88687](./88687-track-cross-workflow-reads-with-per-compile-recorder.md).

## Alternatives Considered

- Restoring the host after parsing still exposes the source during validation.
- A batch worker would defer diagnostics and require batch preparation for
  callers who only want to inspect a document.

## Consequences

Resolved workflows remain usable after a failed parse or a retry. New settings
must be supplied where they first apply: engine inspection, full parsing or
compilation. Shared reporting and import services still require serial use of
each host.

*Reviewed by the PR author.*
