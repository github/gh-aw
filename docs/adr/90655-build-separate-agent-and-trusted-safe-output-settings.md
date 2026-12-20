# Build separate safe-output settings for agents and trusted jobs

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90655](https://github.com/github/gh-aw/pull/90655)
- **Issue:** [#90649](https://github.com/github/gh-aw/issues/90649)

## Context

The compiler called the handler catalog separately for the agent and publishing jobs. Both paths repeated the protected-file rules. Agent filtering also edited nested tool maps in place, making it unsafe to reuse a handler result across audiences.

Issue #90649 asks for two results built from the same rules: agent settings that carry tool limits, schema adjustments, and the continuation route, and trusted settings that keep credential references, per-tool credentials, the publishing footer, and private routing. Its acceptance criteria require that each result be built independently and that descriptions, targets, required fields, protected files, and authorization settings stay unchanged.

Forces:

- Credentials and private routing must not reach the agent-facing config.
- The publishing job must keep its credential references and destinations.
- Tool metadata, schema adjustments, and protected-file behavior must not change.
- Compile-time inputs (engine files, checkout paths, queue scope, dynamic targets, and recorded workflow lookups) stay with the compiler.

## Decision

Move the handler rules that both audiences share into `pkg/workflow/safeoutputs` and expose two builders:

- `ProtectedFiles.AgentHandler` copies the handler and removes credential references, trusted review settings and private routing. After assembly the compiler calls `SanitizeAgentConfig` to neutralize direct fields referring to unavailable jobs.
- `ProtectedFiles.TrustedHandler` builds the publishing-job handler config. It keeps credential references and per-tool credentials, and it appends the publishing footer through `AppendBodyFooters`.
- `NewToolsMeta` derives required-field changes and property injections. The compiler supplies catalog descriptions, repository parameters from `RepoParameter`, normalized item schemas and dynamic tools.

The compiler still resolves engine files, checkout paths, queue scope, dynamic targets, and recorded workflow lookups, and still renders jobs and mints tokens. `pkg/workflow/README.md` documents what each audience may receive.

## Alternatives Considered

1. **Filter one shared result in place.** This would make the publishing settings depend on whether the agent settings had already been prepared.
2. **Duplicate the rule builders in the compiler, one set per audience.** This gives each view its own code path with no shared types. It would copy the protected-file, tool-metadata, and footer rules, so a fix in one copy could leave the other behind, which is the drift this PR is meant to remove.
3. **Move only the agent view into `safeoutputs`.** This keeps the trusted build in `pkg/workflow`, but the shared rules would still be split across two packages, and the publishing side would still need its own copy of the footer and protected-file logic.

## Consequences

Positive:

- Both audiences share protected-file rules. Agent filtering operates on a private copy.
- Each result can be tested from its supplied settings and resolved inputs, and preparing one does not change the other.
- Serial and parallel compilation can share the same recorded lookups for dynamic targets.

Negative:

- The `safeoutputs` package gains a larger exported surface (`AppendBodyFooters`, `DotFolderExcludes`, `IssueIntentRequired`, `SanitizeAgentConfig`, `NewToolsMeta`), which callers in `pkg/workflow` must use. This widens the API that must be kept stable.
- New trusted fields must be excluded from the agent copy. Tool metadata keeps its existing wire format and the compiler retains a Go type alias.

Reviewed by the PR author.
