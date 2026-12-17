# Finish parsing without restoring a compiler run

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89523](https://github.com/github/gh-aw/pull/89523)
- **Issue:** [#89517](https://github.com/github/gh-aw/issues/89517)

## Context

Parsing a workflow (from a file, a string, or an editable document) ran on the
reusable compiler itself. It reset the per-workflow parse state, made the source
the host's current run, and restored an idle compiler on every exit. A caller
that only wanted to inspect a source therefore replaced the state of the
compiler that would later compile another workflow. Engine overrides,
strictness, the active import request and read-evidence tracking all lived on
the host during validation. Issue #89517 asks that parsing return its results
and release its own working state, without requiring a current workflow on
the host.

## Decision

Parsing runs on a per-call resolver. `sourceResolver` builds it from the host's
long-lived configuration (base engine catalog, verifiers, repository config,
shared action and import caches). `workflowResolver` adds the parse inputs and
its own run state. The host does not install that state.

When the parse ends, `acceptResolution` hands back only what the host must keep:
the file contribution, diagnostics, and workflow read evidence. Compilation
still binds the parsed declarations to the compiling host and starts a fresh job
graph. Engine inspection (`ResolveEffectiveEngineID`, `ResolveEffectiveEngineConfig`)
uses the same resolver factory, so it leaves the host's `markdownPath` and the
shared import request unchanged.

## Alternatives Considered

- **Keep the save and restore around parsing (`resetForParse` and `finishFile`).**
  Rejected by the issue's motivation. The host still holds a current workflow
  during validation, and every exit path must restore it. The new tests check
  that the configured model validator sees an empty host run.
- **Parse on a batch worker clone (`CloneForWorker`) and merge its outcome.**
  Batch compilation already merges worker reads. The PR instead copies only the
  inputs a parse needs, so a parse does not inherit batch-only state. The
  rationale is inferred from the diff; the PR description does not state it.

## Consequences

Positive:

- A parse no longer changes the host's current source, markdown path, or idle
  state. A failed parse, a corrected retry, and a later compile of the first
  document keep their own settings and step numbers
  (`TestParseWithoutInstallingWorkflow`).
- Reads made during parsing still reach the host, so lock-change replay sees
  them (`TestCompilerWorkerInspectionReadsDuringParse`).

Negative:

- The resolver copies host fields by hand in two places (`sourceResolver` and
  `workflowResolver`). A new host setting that parsing needs must be added to
  both, or it silently takes its zero value. `TestCompilerWorkerFieldOwnership`
  guards only part of this.
- `importRequestBound` couples `SetContext` to the active resolver request. The
  coupling is hidden and must be kept in step with the import cache.
- Tests that called `resetForParse` now call `configureGHESCompatibility`
  directly, so they depend on the narrower helper.
