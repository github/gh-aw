# Complete and check one explicit job graph

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89767](https://github.com/github/gh-aw/pull/89767)
- **Issue:** [#89761](https://github.com/github/gh-aw/issues/89761)

## Context

[ADR-89543](./89543-assemble-activation-and-agent-on-build-graph.md) and [ADR-89607](./89607-assemble-optional-jobs-on-the-build-graph.md) gave job producers a shared graph. Completion still installed that graph on the reusable compiler. Lint then had to consult the compiler's jobs to match generated checkouts against the emitted workflow.

The graph and the document answer different questions. The graph tells us which steps the compiler generated. Only the final document tells us where those steps ended up, for example after Windows setup steps were inserted.

## Decision

One `JobManager` belongs to job assembly through rendering. Passes that only need the graph are methods on it. Passes that also need compiler services take the graph explicitly.

1. Apply built-in augmentations before completing `conclusion` dependencies. Apply permissions and overrides, then check dependencies.
2. Resolve typed contributions and replace the jobs only after every contribution succeeds. Continue wiring tokens, applying guards and checking runner limits on those jobs.
3. Embed activation metadata before indexing checkout steps. Runner checks, checkout indexing and rendering use the same alphabetical traversal. Rendering returns positions adjusted for runner-specific insertions.
4. Validate the exact bytes returned to the caller. Lint receives generated action references and checkout positions, not the job graph. Reject mismatched step counts rather than trusting an exemption. GitHub App validation consumes a generated step's exemption at most once, so an authored copy must still pass the normal checks.

## Alternatives Considered

- **Keep the graph on the compiler.** This would require every exit path to clear it before the next workflow.
- **Freeze the graph after assembly.** Late dependency changes, overrides and metadata would make the snapshot stale.
- **Infer origins from the final YAML.** An authored step can look identical to a generated one.

## Consequences

The compiler no longer retains a job graph. Standalone builder tests supply a fixture graph, while end-to-end tests inspect emitted jobs. A future transformation that moves steps must also update their positions. This decision does not change the workflow language, permissions, validation rules or emitted YAML.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
