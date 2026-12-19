---
title: Using Serena
description: Configure the Serena MCP server for semantic code analysis and intelligent code editing in your agentic workflows.
sidebar:
  order: 5
---

[Serena](https://github.com/oraios/serena) is an MCP server that enhances AI agents with IDE-like tools for semantic code analysis and manipulation. It supports **30+ programming languages** through Language Server Protocol (LSP) integration, enabling agents to find symbols, navigate code relationships, and edit at the symbol level — ideal for navigating and editing large, well-structured codebases.

## Quick Start

### Recommended: Import shared workflow

The preferred way to add Serena is to copy the file [`shared/mcp/serena.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/mcp/serena.md) into your repo and import it into your workflow, which configures the complete MCP server automatically:

```aw wrap
---
on: issues

engine: copilot

permissions:
  contents: read
# NOTE: first copy `shared/mcp/serena.md` into your repository before importing it

imports:
  - uses: shared/mcp/serena.md
    with:
      languages: ["go", "typescript"]
---
```

For Go-only workflows, use the convenience wrapper (copy [`shared/mcp/serena-go.md`](https://github.com/github/gh-aw/blob/main/.github/workflows/shared/mcp/serena-go.md) into your repository before importing it):

```aw wrap
---
on: issues

engine: copilot

permissions:
  contents: read
# NOTE: first copy `shared/mcp/serena-go.md` into your repository before importing it

imports:
  - shared/mcp/serena-go.md
---
```

The Go wrapper installs pinned gopls v0.22.0 in the runner tool cache and exposes
it to Serena through a read-only mount. Before the agent starts, Serena's native
project health check exercises semantic symbol analysis in the configured
container. Installation errors, language-server startup failures, and a
four-minute health-check timeout fail preflight with an explicit error.

### Example: Code Analysis

```aw wrap
---
engine: copilot

permissions:
  contents: read

imports:
  - uses: shared/mcp/serena.md
    with:
      languages: ["go"]

tools:
  github:
    toolsets: [default]
---

# Code Quality Analyzer

Analyze Go code for quality improvements:
1. Find all exported functions and check for missing documentation
2. Identify code patterns and suggest improvements
```

## Language Support

Serena supports **30+ programming languages** through Language Server Protocol (LSP):

| Category | Languages |
| ---------- | ----------- |
| **Systems** | C, C++, Rust, Go, Zig |
| **JVM** | Java, Kotlin, Scala, Groovy (partial) |
| **Web** | JavaScript, TypeScript, Dart, Elm |
| **Dynamic** | Python, Ruby, PHP, Perl, Lua |
| **Functional** | Haskell, Elixir, Erlang, Clojure, OCaml |
| **Scientific** | R, Julia, MATLAB, Fortran |
| **Shell** | Bash, PowerShell |
| **Other** | C#, Swift, Nix, Markdown, YAML, TOML |

> [!NOTE]
> Some language servers require additional dependencies. Most are automatically installed by Serena, but check the [Language Support](https://oraios.github.io/serena/01-about/020_programming-languages.html) documentation for specific requirements.

## Available Tools

Serena provides semantic code tools organized into three categories:

| Category | Tools |
| ---------- | ------- |
| **Symbol Navigation** | `find_symbol`, `get_symbols_overview`, `find_referencing_symbols`, `search_for_pattern` |
| **Code Editing** | `replace_symbol_body`, `insert_after_symbol`, `insert_before_symbol`, `replace_lines` |
| **Project Management** | `activate_project`, `onboarding` |

Call `activate_project` with the workspace path before using other Serena tools. See the [Serena Tools Reference](https://oraios.github.io/serena/01-about/035_tools.html) for the full list.

## Usage Examples

### Find Unused Functions

```aw wrap
---
engine: copilot

imports:
  - shared/mcp/serena-go.md

tools:
  github:
    toolsets: [default]
---

# Find Unused Code

1. Configure memory: `mkdir -p /tmp/gh-aw/cache-memory/serena`
2. Use `find_symbol` and `find_referencing_symbols` to identify unused exports
3. Report findings
```

## Best Practices

- Pre-create the cache directory (`mkdir -p /tmp/gh-aw/cache-memory/serena`) for faster operations — Serena reuses language server indexes across runs. Pin the key with `tools.cache-memory.key: serena-analysis` in frontmatter to persist it.
- Prefer symbol-level operations (`replace_symbol_body`) over file-level edits.
- Combine Serena with other tools like `github`, `edit`, and `bash` for complete workflows.
- For large codebases, start with targeted analysis of specific packages before expanding scope.

## Troubleshooting

**Language server not found:** For Go, use `shared/mcp/serena-go.md` to install
gopls and check semantic readiness before the agent starts. Inspect the
`Expose Go to Serena container` and `Check Serena Go semantic analysis` step
logs for installation or startup errors. Other language servers may require
additional dependencies.

**Memory permission issues:** Ensure cache directory exists with proper permissions: `mkdir -p /tmp/gh-aw/cache-memory/serena && chmod 755 /tmp/gh-aw/cache-memory/serena`

**Slow initial analysis:** Expected behavior as language servers build indexes. Subsequent runs use cached data.

## Learn More

- [Imports Reference](/gh-aw/reference/imports/) - Full imports and `import-schema` syntax
- [Using MCPs](/gh-aw/guides/mcps/) - General MCP server configuration
- [Tools Reference](/gh-aw/reference/tools/) - Complete tools configuration
- [Serena GitHub Repository](https://github.com/oraios/serena) — official repo and [documentation](https://oraios.github.io/serena/)
- [Language Support](https://oraios.github.io/serena/01-about/020_programming-languages.html) - Supported languages and dependencies
- [Serena Tools Reference](https://oraios.github.io/serena/01-about/035_tools.html) - Complete tool documentation
