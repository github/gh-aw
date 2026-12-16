# ADR-89221: Separate resolved workflows from compilation

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

A caller can parse a workflow once, inspect it, and compile it several times.
Previously the workflow carried executable engine adapters and the compiler
could write derived runner metadata into its input even when validation failed.
[Issue #89212](https://github.com/github/gh-aw/issues/89212) asks for one
resolved workflow that callers can edit between attempts without carrying
state from an earlier compile.

### Decision

Keep the resolved settings and pure queries in `pkg/workflow/model`. The
compiler exposes the same workflow type through an alias. The model owns
imported and inline engine definitions, not the executable adapters. If one
compiler parses a workflow and another renders it, the rendering compiler
supplies the adapters.

Keep the authored document as a snapshot. Accessors return independent
collections. Each compile derives metadata on a working copy and detaches
the nested collections it writes. Callers that need compilation results,
such as the source hashes used to check an SBOM, read them from the result.

### Alternatives Considered

- A second compiler-owned workflow type would require keeping two sets of
  fields and conversions in sync.
- Copying the entire workflow on every compile would duplicate large,
  unchanged settings and would not separate engine services from data.

### Consequences

The model cannot import the compiler. New compiler behavior belongs on the
compiler side, and any new write to nested input data needs an isolated copy.
For example, clearing a directly supplied runner removes explicit runner
metadata from the next output without changing the input. Authored syntax
and compiled lock files stay the same.

---

*Reviewed by the PR author.*
