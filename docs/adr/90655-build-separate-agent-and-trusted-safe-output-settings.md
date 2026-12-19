# Build separate safe-output settings for agents and trusted jobs

- **Status:** Draft
- **Deciders:** rabeckett (PR author), pending review
- **Date:** 2026-12-19
- **PR:** [#90655](https://github.com/github/gh-aw/pull/90655)
- **Issue:** [#90649](https://github.com/github/gh-aw/issues/90649)

## Context

The compiler built one safe-outputs config from the handler catalog and then edited a copy for the agent job. `stripTrustedJobHandlerKeys` removed `github-token`, `head-github-token`, trusted `review` settings, and the private destination and hop policy of `request_continuation`. `sanitizeAgentSafeOutputsConfig` separately neutralized references to jobs the agent cannot see. Because the two audiences shared one build and were then filtered, a change to a handler rule could give the agent and the publishing job different views of the same workflow.

Issue #90649 asks for two results built from the same rules: agent settings that carry tool limits, schema adjustments, and the continuation route, and trusted settings that keep credential references, per-tool credentials, the publishing footer, and private routing. Its acceptance criteria require that each result be built independently and that descriptions, targets, required fields, protected files, and authorization settings stay unchanged.

Forces:

- Credentials and private routing must not reach the agent-facing config.
- The publishing job must keep its credential references and destinations.
- Tool metadata, schema adjustments, and protected-file behavior must not change.
- Compile-time inputs (engine files, checkout paths, queue scope, dynamic targets, and recorded workflow lookups) stay with the compiler.

## Decision

Move the handler rules that both audiences share into `pkg/workflow/safeoutputs` and expose two builders:

- `ProtectedFiles.AgentHandler` builds a handler config for the agent. It removes credential references, trusted review settings, and private routing, and it neutralizes references to unavailable jobs through `SanitizeAgentConfig`.
- `ProtectedFiles.TrustedHandler` builds the publishing-job handler config. It keeps credential references and per-tool credentials, and it appends the publishing footer through `AppendBodyFooters`.
- `NewToolsMeta` derives tool metadata (description suffixes, repo parameters, required-field changes, property injections, and item schemas) from the selected tools.

The compiler still resolves engine files, checkout paths, queue scope, dynamic targets, and recorded workflow lookups, and still renders jobs and mints tokens. `pkg/workflow/README.md` documents what each audience may receive.

## Alternatives Considered

1. **Keep one build and filter it per audience (status quo).** `stripTrustedJobHandlerKeys` and `sanitizeAgentSafeOutputsConfig` would stay in the compiler and run after the trusted build. This is the smallest change, but the agent view remains a derived copy. Any new credential or routing key must be remembered in the filter, and nothing forces the two views to agree.
2. **Duplicate the rule builders in the compiler, one set per audience.** This gives each view its own code path with no shared types. It would copy the protected-file, tool-metadata, and footer rules, so a fix in one copy could leave the other behind, which is the drift this PR is meant to remove.
3. **Move only the agent view into `safeoutputs`.** This keeps the trusted build in `pkg/workflow`, but the shared rules would still be split across two packages, and the publishing side would still need its own copy of the footer and protected-file logic.

## Consequences

Positive:

- The agent and publishing settings come from the same rule set. The agent config omits credentials and private routing by construction, not by a later filter.
- Each result can be tested from its supplied settings and resolved inputs, and preparing one does not change the other.
- Serial and parallel compilation can share the same recorded lookups for dynamic targets.

Negative:

- The `safeoutputs` package gains a larger exported surface (`AppendBodyFooters`, `DotFolderExcludes`, `IssueIntentRequired`, `SanitizeAgentConfig`, `NewToolsMeta`), which callers in `pkg/workflow` must use. This widens the API that must be kept stable.
- The `ToolsMeta` type moves across package boundaries, so existing tests and generated-file consumers must follow the alias. Any mistake here changes tool metadata.
- Protected-file and tool-metadata output must stay byte-for-byte compatible. The current tests check this for the moved functions, but the full compiled-output comparison is not confirmed in this draft.
