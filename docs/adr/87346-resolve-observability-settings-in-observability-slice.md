# ADR-87346: Resolve Observability Settings Only in the Observability Slice

**Date**: 2026-12-11\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87324](https://github.com/github/gh-aw/issues/87324), [PR #87346](https://github.com/github/gh-aw/pull/87346), [ADR-87313](./87313-let-skip-conditions-own-import-merging.md)

## Context

Observability (OTLP) settings were resolved in several places. An import merge rewrote the main workflow's raw `observability` frontmatter map, metadata references (`${{ github.aw.metadata.<key> }}`) were resolved separately, and readers used either the merged view or only the local settings. Main and imported workflows also decoded settings differently, including an undocumented import-only `metrics_url` alias. Issue #87324 asks for a single owner for all observability resolution while keeping the compiled output unchanged.

## Decision

- The observability slice (`pkg/workflow/feature/observability`) is the only code that resolves observability settings. It defines `Config` (one document's decoded section), `Resolved` (effective merged state), `Decode`, `Resolve(main, imports, rootMetadata)`, and `DryRun()`.
- Main and imported documents use the same decoder. The import-only `metrics_url` alias is dropped.
- Resolution runs in the early settings phase (`resolveObservability`, reached from `resolveSettingsFeatures`) before environment merging. Metadata references are resolved against the root workflow's metadata into slice-owned values, without mutating parser frontmatter maps.
- The compiler no longer uses `ImportsResult.MergedObservability` or writes merged results into `RawFrontmatter`. Readers that still look in the raw map (for example, the OTLP GitHub App token mint step) receive a projection (`ProjectRaw`) only when imports contribute and main has not disabled observability. This keeps today's projection shape until those readers migrate.
- Three opt-out states are preserved: unset, main `otlp: false` (which blocks imported endpoints, attributes, GitHub App auth, and enterprise defaults), and configured.

## Alternatives Considered

- **Keep the compiler-side import merge into `RawFrontmatter`** (the removed `mergeImportedObservability` path). Rejected: it leaves two owners (import resolver and compiler) and mutates parser frontmatter maps. The new tests assert that the main and imported frontmatter maps are left unchanged.
- **Keep the compiler reading `ImportsResult.MergedObservability`.** Rejected: the issue requires compilation to stop using the resolver's merged result. `gh aw doctor` still uses it, so that path is retired only in a follow-up.
- **Keep a separate import-only decoder that accepts `metrics_url`.** Rejected: the linked issue reports the alias is rejected by the workflow schema and unused in repository workflows. One decoder keeps main and import behavior in agreement.

## Consequences

**Positive**
- One owner for observability resolution, and main and imported workflows share one decoder.
- Parser frontmatter maps are no longer mutated during metadata resolution.
- Authored environment keys still take precedence over compiler telemetry keys, and emitted-YAML tests are specified for this case.

**Negative**
- Two read paths remain temporarily: the raw-map projection used by the GitHub App token mint step, and `gh aw doctor`'s use of the resolver's merged result. Both need follow-up migrations.
- Dropping `metrics_url` changes behavior for any import that set it. The linked issue reports no repository workflow uses it, but external users could be affected.

---

*Drafted by the Design Decision Gate from PR #87346 evidence (PR body, linked issue #87324, changed files). The PR author should review and complete it.*
