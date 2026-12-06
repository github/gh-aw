---
description: Configure read-only symbol tools and structural diffs with tools.lsp.
---

# LSP Configuration

LSP is experimental. Use `tools.lsp.languages` to select built-in servers, then enable read-only symbol MCP, structural diffs, or both. Neither consumer requires Copilot.

```yaml
tools:
  lsp:
    languages: [go, typescript, javascript]
    mcp: true
```

## Read-only symbol tools

Set `mcp: true` to expose `list_symbols`, `get_symbol`, `find_symbol`, and `find_references`. Engines with an MCP client use their normal transport; engines without one use the `lsp` CLI proxy. MCP requires a Linux runner with Docker, a primary repository checkout, and the built-in MCP Gateway. Rust requires Linux x64.

Use `list_symbols` on a checkout-relative path to discover symbols in the pre-agent snapshot. Use `find_symbol` and `find_references` for supported languages in the live, read-only checkout. YAML supports only `list_symbols` and `get_symbol`. The server cannot edit files or run commands.

## Structural diffs

Set `structural-diffs: true` for unfiltered capture, or use `structural-diff` to set optional checkout-relative `includes` and `excludes` Git globs. Do not combine `structural-diff` with `structural-diffs: false`. Filters affect structural capture only, not MCP.

```yaml
tools:
  lsp:
    languages: [go, yaml]
    structural-diff:
      includes: ["pkg/**", ".github/**"]
      excludes: ["**/*.generated.go"]
```

## Built-in languages

| `languages` selectors | Read-only MCP | Structural diffs |
|---|---|---|
| `csharp`, `go`, `javascript`, `markdown`, `python`, `typescript`, `yaml` | Yes | Yes |
| `java`, `rust` | Yes | No |

JavaScript and TypeScript share one installation and select different extensions. Java uses a private JDK without changing `JAVA_HOME`. Rust MCP installs a pinned standalone analyzer without a Rust toolchain; it does not load Cargo metadata or run build scripts. If both consumers are enabled, every selected language must support both.

Before adding or changing asset pins, follow the [LSP tools reference](https://github.github.com/gh-aw/reference/tools/#language-server-protocol-lsp). Pin verified release digests; do not introduce custom executables into these consumers.

## Migrate removed native Copilot LSP

Run `gh aw fix <workflow> --write`, then recompile. The codemod migrates recognized built-in declarations from top-level `lsp`, `engine.lsp`, or `tools.lsp.servers` to `tools.lsp.languages` with `mcp: true`. It removes the obsolete `tools.lsp.agent` flag without enabling MCP for configurations that explicitly disabled native LSP. Existing structural diff settings are preserved. For custom commands, args, extensions, version overrides, or ambiguous declarations, choose a supported built-in or configure a separate `mcp-servers` entry manually.

If MCP prerequisites conflict, the codemod reports the conflict and leaves the source unchanged. It resolves remote dependencies only from the local cache and requires commit SHA pins. Recompile workflows that import a migrated shared file separately.

Read-only MCP replaces symbol lookup, not native diagnostics, rename, or refactoring actions. Update prompts that depend on those operations.

## Prompting guidance

State the semantic goal first and limit lookups to relevant files or symbols. Use discovery before deeper reference analysis, require file-and-line evidence, and fall back to scoped text search if symbol data is unavailable.
