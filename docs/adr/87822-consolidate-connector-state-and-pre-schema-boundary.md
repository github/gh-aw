# ADR-87822: Consolidate connector state behind an explicit pre-schema boundary

- **Date**: 2026-12-12
- **Status**: Accepted
- **Deciders**: rabeckett (PR author)

### Context

Connector declarations and imports can add triggers, MCP servers, safe outputs, and inference settings. The native schema validates those expanded settings, so expansion must happen before schema validation. The authored source document must remain unchanged for hashing and linting. After expansion, compiler code previously tracked resolved connectors, webhook subscriptions, and inference authentication provenance in three separate workflow-data fields.

### Decision

Keep connector discovery and expansion in the pre-schema phase for file and string compilation. Consume the connector declarations in the working frontmatter without modifying the authored source. Keep structured connector imports for expansion and CLI setup. After expansion, store resolved connectors, webhook subscriptions, and inference authentication provenance together in a plain value struct on workflow data. Value storage preserves the existing dry-run shallow-copy and change-reporting behavior.

### Alternatives Considered

- **Keep the three root fields.** This avoids migrating callers but keeps one subsystem's state scattered across the shared workflow data.
- **Move connectors into a post-schema feature slice.** This would make their layout resemble optional features but would validate before their generated settings exist, or require splitting expansion from resolution solely to fit that layout.

### Consequences

Downstream consumers read from one typed state, and the shared workflow data has two fewer root fields. Connectors intentionally retain a separate preprocessing path rather than following the post-schema feature-slice pattern. The change does not alter workflow syntax, import behavior, or compiled output.

*Reviewed on behalf of the PR author.*
