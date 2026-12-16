# ADR-89283: Read the workflow environment once per prompt phase

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

The compiler read the workflow environment twice during validation and once
for each prompt step. [Issue #89279](https://github.com/github/gh-aw/issues/89279)
asks for one read per phase without changing which values a prompt can use.

### Decision

Validation reads the original values once. It checks top-level expressions
first, then uses the same values to check whether prompt references resolve
to credentials. A name alone cannot distinguish a public region from one
bound to a secret.

After any dry-run filtering, job generation reads the current environment
once. Prompt steps, structural analysis and prepared work-queue jobs need
only the names. Each keeps its own exceptions: structural analysis sets a
fixed `PATH`, while queue jobs keep their queue settings. Checkout bindings
in the system prompt also need the values to exclude credential references.

Each prompt step clears inherited names unless it has an explicit binding. For
example, if the main workflow overrides an imported `REGION`, a step that
selects `${{ env.REGION }}` keeps that expression. Other steps clear `REGION`.

### Alternatives Considered

- Passing validation's map to the step writer would retain names removed
  by dry-run filtering and expose values the writer does not need.
- Caching the map between compiles could hide a caller's edits to the YAML.

### Consequences

A five-step prompt now needs two reads instead of seven. Even when no names
are filtered, generation reads the current environment independently. This
keeps the original YAML authoritative and preserves diagnostic order, lock
output and source attribution.

---

*Reviewed by the PR author.*
