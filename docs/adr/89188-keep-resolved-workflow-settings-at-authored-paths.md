# ADR-89188: Keep Resolved Workflow Settings at Their Authored Paths

**Date**: 2026-12-15\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

`FeatureSlices` kept independently decoded settings together during the compiler cleanup. It no longer marks a meaningful boundary: readers find permissions directly on the workflow, network under the wrapper, and memory under the wrapper even though authors declare it under tools. [Issue #89186](https://github.com/github/gh-aw/issues/89186) retires the wrapper without changing authored syntax or compiled output.

### Decision

Keep one resolved workflow model and put settings where authors declare them. Top-level settings such as network sit at the root. The existing trigger summary owns the resolved `on:` settings alongside the trigger facts it already carries; `check-for-updates` and `user-rate-limit` each retain one owner. The existing typed tools section owns resolved memory, work queue, timeouts, and language server settings without changing tool declarations, engine grants, or how custom MCP servers are named.

Keep derived data distinct where it has no authored key path: document provenance stays separate from authored `source:`, the display name stays separate from authored `name:`, and prompt fragments live with the prompt. Environment sources stay with the resolved environment. Keep the existing standalone feature decoders and separate execution-role inputs. Moving the model to its own package and relocating compiler-dependent methods are follow-up work.

### Alternatives Considered

- **Keep `FeatureSlices` and document the exceptions.** This avoids migrating readers but keeps the mismatch between authored paths and the resolved model.
- **Introduce new domain groups or move to the leaf package now.** New groups would add another naming convention. Moving packages now would combine the layout change with method and import changes, making compatibility harder to verify.

### Consequences

- Each setting has one discoverable owner. The ownership manifest checks that the move does not introduce duplicates or leave fields unclassified.
- Compiler and CLI readers, test fixtures, and redacted dry-run paths must move together. Dry-run and rendering still isolate their copies, and redacted logging must not expose values.
- Workflow syntax and generated lock bytes stay unchanged. Local recompilation of 381 workflows produced no lock changes; Wasm goldens also passed.

---

*Reviewed by the PR author.*
