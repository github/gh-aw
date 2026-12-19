# Separate custom MCP declarations from connection decoding

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90584](https://github.com/github/gh-aw/pull/90584)
- **Issue:** [#90576](https://github.com/github/gh-aw/issues/90576)

## Context

Custom MCP server settings (`mcp-servers:` entries) were read by functions inside `pkg/workflow`, including `getMCPConfig`, `parseMCPServerConfig`, and `decodeMCPServerInventory`. Because these readers lived in the compiler package, testing them required building the workflow compiler.

The same authored settings serve two consumers with different needs:

- **Discovery and inspection** need the values as the author wrote them: custom fields, an authored `npx` command with its arguments, and servers whose names match built-in tools. A `url` alone must not set a type.
- **Startup, environment preparation, and runtime checks** need validated transport settings: unknown properties rejected, HTTP inferred from `url`, and `npx` or `uvx` moved to a container entrypoint with their arguments passed once.

Issue #90576 asks that both forms be testable without compiling a workflow. Import precedence, inspection output, generated server settings, and existing error messages must stay unchanged.

## Decision

Create the `pkg/workflow/mcpconfig` package. It imports `pkg/parser`, `pkg/types`, and `pkg/workflow/model`, but not `pkg/workflow`, so it can be tested in isolation. It provides two readers:

- `ReadDeclaration` and `DecodeInventory` return the authored declaration for discovery and inspection. They keep custom fields, do not infer a type, and do not apply container defaults. `tools_parser.go` and `workflow_builder.go` use them.
- `DecodeConnection` validates known properties, resolves the transport type, parses the CA certificate, applies the well-known container for `npx` and `uvx`, and returns the startup settings. Docker image collection, Azure OIDC validation, MCP environment preparation, container validation, and shared MCP config loading call this reader.

The result of `DecodeConnection` is never written back into a declaration. `pkg/workflow/mcpconfig/README.md` records which reader to use. The compiler still owns import precedence, tool grants, image pinning, and rendering.

## Alternatives Considered

These alternatives are reasoned from the PR diff and issue text. The author should confirm which ones were actually considered.

1. **Keep one reader in `pkg/workflow` and export test helpers.** This is the smallest change. Tests would still depend on the compiler package, and the distinction between authored and resolved values would remain implicit in each caller.
2. **Use one normalized decoder for every caller.** Inspection would then see the `npx` container rewrite and the inferred HTTP type, which changes what authors see. `TestDeclarationAndConnection` checks that `ReadDeclaration` keeps `command` as `npx`, leaves `container` empty, and keeps the original arguments.
3. **Add a mode flag to a single decoder.** One function with a "connection or declaration" switch would keep the parsing in one place, but callers could pass the wrong mode without a compile-time signal.

## Consequences

Positive:

- Contributors can test declaration reading and connection decoding in `pkg/workflow/mcpconfig` without compiling a workflow. `declaration_test.go` covers both forms.
- Inspection and discovery keep authored values, so an `npx` server still shows its original command and arguments.
- MCP declaration and connection logic moves out of `pkg/workflow`, which makes the compiler package smaller.

Negative:

- Both readers parse the same keys (`command`, `args`, `env`, `headers`, `url`, and others). A new property must be added to the correct reader, and the two can drift apart.
- Callers must choose the right reader. Using `ReadDeclaration` for startup would skip validation and container assignment without any compile error.
- The change touches 20 files, including a test file moved to the new package. Behavior preservation depends on the existing `pkg/workflow` tests continuing to pass after the switch to `DecodeConnection`.
