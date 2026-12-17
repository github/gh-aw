# Deliver both Markdown catalogs from one scan

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89539](https://github.com/github/gh-aw/pull/89539)
- **Issue:** [#89534](https://github.com/github/gh-aw/issues/89534)

## Context

Compilation scans Markdown agent and prompt sources once and produces two
catalogs. The workflow-only catalog holds the records that activation needs.
The full catalog also includes repository agents that the workflow does not
reference, and the lock header needs it.

Before this change, `prepareWorkflowYAML` passed the workflow-only catalog to
activation and stored the full catalog on `compileState`. The header read that
hidden field. If the field was nil, `generateManifestHeader` scanned the
sources again. The header could therefore depend on per-compile state, and a
second read could show a repository agent that changed after activation's scan.

## Decision

`prepareWorkflowYAML` keeps the full catalog returned by the single scan and
stores it in a `headerInventory` value on `yamlFinalization`, next to the
secret and action inventories. `generateWorkflowHeader` and
`generateManifestHeader` receive that inventory instead of separate secret and
action slices. The manifest header clones the record list before it replaces
repeated entries with references, so activation's records are never changed.

Activation receives only the workflow catalog. Repository-only records appear
in the lock header. Neither catalog needs to be saved on the compiler.

## Alternatives Considered

- **Keep the catalog on `compileState` and let the header read it.** This is
  the previous design. It keeps hidden per-compile state that must be reset,
  and a nil value silently triggers a rescan.
- **Recollect the catalog inside the header.** This reads repository agent
  files a second time. The header could then disagree with the activation scan,
  even if the workflow itself did not change.
- **Pass the full catalog as another positional argument.** Grouping the three
  inventories instead keeps the header inputs together without giving the
  header access to the whole document.

## Consequences

### Positive

- One scan supplies activation and the lock header. A repository agent changed
  after the scan does not change the header (covered by
  `TestCompilerMarkdownMetadataStaysWithPreparedDocument`).
- `compileState` no longer holds a full catalog, so there is one less field to
  reset between compiles.
- Each catalog's scope is named in the code and documented in
  `pkg/workflow/README.md`.

### Negative

- Direct header callers must supply the records they need. An empty inventory
  means no records, not a request to discover them.
- The prepared document retains the full catalog until header generation.

---

Reviewed by the PR author.
