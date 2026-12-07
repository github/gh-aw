---
description: Language Server Protocol (LSP) configuration reference for GitHub Agentic Workflows — frontmatter syntax, supported servers, and file extension mapping.
---

# LSP Configuration

> ⚠️ **Experimental.** LSP emits a compile-time warning and may change. Native agent LSP requires `engine: copilot`. Read-only symbol MCP and structural diffs do not require Copilot.

> ⚠️ **Deprecated.** Native Copilot agent LSP (`agent: true`, the default, `tools.lsp.servers`, and the legacy top-level `lsp` map) is deprecated. Use `tools.lsp.mcp: true` with `agent: false`. Run `gh aw fix --write` to migrate; the `lsp-agent-to-mcp` codemod converts built-in servers to `tools.lsp.languages` and skips custom servers, extensions no MCP backend covers, `pins.java`, and `mcp-servers.lsp` conflicts.
>
> ```yaml
> tools:
>   lsp:
>     languages: [go, typescript]
>     mcp: true
>     agent: false
> ```

Use `tools.lsp.languages` to select built-in servers without specifying commands, arguments, or extensions:

```yaml
tools:
  lsp:
    languages: [python, rust]
    mcp: true
    agent: false
```

Agent LSP is enabled by default. `structural-diffs: true` only accepts `go`, `javascript`, `markdown`, `python`, `typescript`, and `yaml` in `languages`; these have trusted installers configured for isolated analysis. To use additional servers with the agent in the same workflow, declare them under `tools.lsp.servers`. Set `agent: false` for structural analysis without native agent LSP.

Rust remains excluded from structural diffs until the standalone analyzer produces symbol-backed edits in the pinned Linux sandbox. The opt-in acceptance test uses the [rust-analyzer 2026-11-30 Linux x86-64 GNU archive](https://github.com/rust-lang/rust-analyzer/releases/download/2026-11-30/rust-analyzer-x86_64-unknown-linux-gnu.gz) and verifies its SHA-256 before extraction. On an x86-64 Linux runner with the compiler's pinned analysis image already loaded in Docker, run:

```bash
GH_AW_TEST_RUST_ANALYZER_ARCHIVE=/absolute/path/to/rust-analyzer-x86_64-unknown-linux-gnu.gz \
  node --test --test-name-pattern='^rust:' actions/setup/js/lsp_structural_diff.integration.test.cjs
```

The test uses in-memory snapshots with no checkout, project configuration, Rust toolchain, or network access in the container. It requires a symbol-backed addition; a successful server launch alone does not qualify.

The compiler generates an `lspServers` block for the Copilot CLI and injects install steps for built-in servers.

Set `tools.lsp.mcp: true` to expose read-only symbol tools through the engine's MCP client or the `lsp` CLI proxy. Engines without an MCP client use the proxy automatically. Set `agent: false` on non-Copilot engines.

## Syntax

```yaml
engine:
  id: copilot

tools:
  lsp:
    servers:
      <language-key>:
        command: <server-executable>
        args: [<arg1>, <arg2>]        # optional
        fileExtensions:
          ".<ext>": <language-id>     # at least one required
```

Each key under `servers` is a server identifier (lowercase, alphanumeric, hyphens, or underscores). The legacy top-level `lsp` map accepts the same definitions but cannot be used alongside `tools.lsp`. Each server definition has:

| Field | Required | Description |
|---|---|---|
| `command` | **yes** | Executable name or path for the language server |
| `args` | no | Command-line arguments passed to the server on startup |
| `fileExtensions` | **yes** | Map of file extension (with leading `.`) to LSP language ID |
| `version` | no | Package version to install for a built-in server that supports overrides. For TypeScript and Markdown, omit it or specify the pinned version. For the built-in Java server, omit it. |

## Built-in Servers

For the server keys below, the compiler injects the install step automatically. They also serve as `tools.lsp.languages` selectors; use `javascript` to select JavaScript extensions with the same TypeScript server.

| Language key | Default version | Install command | Example `command` |
|---|---|---|---|
| `go` | `0.24.0` | `go install golang.org/x/tools/gopls@v0.24.0` | `gopls` |
| `java` | `1.63.0` | Verify and unpack pinned Eclipse JDT LS and Temurin JDK 25 archives on Linux x64 or ARM64 | `gh-aw-jdtls` |
| `markdown` | `2026-02-08` | Download and SHA-256 verify the pinned Marksman release binary | `marksman` |
| `python` | `1.1.399` | `npm install -g --ignore-scripts pyright@1.1.399` | `pyright-langserver` |
| `rust` | n/a | `rustup component add rust-analyzer` | `rust-analyzer` |
| `typescript` | `6.0.3` / `6.1.0` | `npm ci` with the compiler's bundled lockfile | `typescript-language-server` |
| `yaml` | `1.15.0` | `npm install -g --ignore-scripts yaml-language-server@1.15.0` | `yaml-language-server` |

The built-in TypeScript server does not resolve versions at runtime. To use a different version, configure a custom server and install it from your own lockfile.

The Markdown server runs `marksman server` for `.md` and `.markdown`. Installation supports glibc Linux (including WSL) and macOS on x64 and ARM64. Structural analysis uses heading evidence from each isolated snapshot without following links or examining fenced code as another language.

The built-in Rust server uses the active `rustup` toolchain rather than a separate package version.

The Java server uses its own JDK rather than the workflow's `JAVA_HOME` or `runtimes.java`. Java is agent-only; use `tools.lsp.servers` for Java if the same workflow requests structural diffs for other languages.

Language keys not in this table still work — the compiler skips the auto-install step. Use `pre-agent-steps:` to install the server yourself.

### Read-only Rust MCP backend

Select `rust` in `tools.lsp.languages` with `mcp: true` to add the `lsp_mcp_rust.cjs` backend. Before the gateway starts, the compiler installs the SHA-256-pinned rust-analyzer `2026-11-30` Linux x64 release without a Rust toolchain, and mounts it read-only. It provides document symbols, workspace symbol search, and cross-file references for local Rust modules in the live checkout. Rust requires a Linux x64 runner; ARM labels fail compilation. This does not enable Rust structural diffs.

The backend supplies inline crate descriptions rather than loading Cargo metadata. Build scripts, procedural macros, checks, toolchain discovery, and repository configuration are disabled or excluded; the process receives an empty executable search path. The outer MCP container enforces offline execution and a read-only checkout; adapter configuration alone is not a sandbox.

Coverage is limited to eight conventional `lib.rs`, `main.rs`, binary, example, or test crate roots, using Rust edition 2021. Without such roots, up to eight standalone `.rs` files are treated as crates. Dependencies, Cargo features, generated sources, other editions, and cross-crate dependency resolution are not inferred. Hidden, vendored, build-output, and symlink paths are excluded. Startup fails explicitly beyond 50,000 directory entries, 2,000 source files, 1 MiB per file, or 8 MiB of source.

Known source files are refreshed from the live checkout before each workspace query, retaining only file metadata between calls. New files and crate roots require a new backend session; server-side filesystem discovery remains disabled to prevent late repository configuration from being loaded.

Focused backend tests accept an already verified platform-specific analyzer binary through `GH_AW_RUST_ANALYZER_ROOT`, pointing to a directory containing `rust-analyzer`. They exercise live cross-file references and hostile repository configuration without downloading or building repository code.

## LSP-enabled Tools (Copilot Engine)

When agent LSP is configured, Copilot gets semantic code-intelligence tools from the language servers:

| Tool capability | What it's used for |
|---|---|
| Symbol lookup | Find functions, types, methods, constants, classes by symbol name |
| Go to definition / declaration | Jump from usage to source of truth |
| Find references | Discover where a symbol is read/written/called |
| Document / workspace symbols | Enumerate symbols in a file or project scope |
| Hover / type info | Inspect signatures, inferred types, and doc comments |
| Diagnostics | Surface parse/type errors from the language server |
| Rename / refactor actions (server-dependent) | Apply safe symbol renames and structured edits |

> [!NOTE]
> Exact tool names and availability depend on the runtime engine and language server. Prompt for the capability ("find references", "go to definition"), not a hardcoded tool ID.

## Prompting Guidance for Efficient LSP Use

1. **State the semantic goal first** — symbol-level operations (definition, references, diagnostics) before broad grep scans.
2. **Constrain scope early** — name target directories/files and language keys to avoid whole-repo symbol walks.
3. **Use a two-pass flow** — quick symbol discovery first, deeper reference/type analysis only for shortlisted symbols.
4. **Require evidence** — file paths and line numbers for each definition/reference result.
5. **Set fallback behavior** — if LSP data is unavailable, fall back to text search and state lower confidence.
6. **Avoid over-requesting** — only the symbols needed for the current task.

Example intent phrasing:

> "Use LSP capabilities first: find symbol definitions and references for `LSPManager` in `pkg/workflow`, report file:line evidence, then propose the minimal edit."

## Examples

All examples use `tools.lsp` with the read-only MCP server, so they do not require `engine: copilot`.

### TypeScript / JavaScript

```yaml
tools:
  lsp:
    languages: [typescript, javascript]
    mcp: true
    agent: false
```

### Python

```yaml
tools:
  lsp:
    languages: [python]
    mcp: true
    agent: false
```

### Go

```yaml
tools:
  lsp:
    languages: [go]
    mcp: true
    agent: false
```

### Multiple Languages with Structural Diffs

```yaml
tools:
  lsp:
    languages: [go, python, typescript]
    mcp: true
    agent: false
    structural-diffs: true
```

### Custom Server

Wrap a language server without a built-in backend by defining it under `tools.lsp.servers` with `agent: false` and `mcp: true`. Each entry becomes an extra backend of the read-only LSP MCP server and works with any engine.

Install the server in `steps:` under `${RUNNER_TEMP}/gh-aw/lsp-mcp/custom/<name>`. This directory is mounted read-only at `/lsp-mcp/custom/<name>` in an offline container that provides Node.js. Set `command` to an absolute path under that mount, or to an executable name found in its `bin/` directory or root.

```yaml
steps:
  - name: Install Vue language server
    run: npm install --prefix "${RUNNER_TEMP}/gh-aw/lsp-mcp/custom/vue" @vue/language-server

tools:
  lsp:
    languages: [typescript]   # optional built-in backends
    agent: false
    mcp: true
    servers:
      vue:
        command: /lsp-mcp/custom/vue/node_modules/.bin/vue-language-server
        args: ["--stdio"]
        fileExtensions:
          ".vue": vue
```

Rules for custom MCP servers:

- Names use lowercase letters, digits, `-`, or `_`.
- `version` is not allowed; workflow steps install the server.
- Arguments must be single-line strings.
- File extensions must be lowercase and must not overlap built-in or other custom backends.
- Custom servers do not run structural diffs.

With `agent: true` (the default), `tools.lsp.servers` keeps its deprecated meaning as native Copilot agent LSP overrides.

## Network Requirements

Installing LSP servers requires network access to the appropriate package registry. Add the matching ecosystem to `network.allowed`:

| Language | Ecosystem to add |
|---|---|
| `python`, `typescript`, `yaml` | `node` |
| `go` | `go` |
| `rust` | `rust` |

```yaml
network:
  allowed:
    - node   # for npm-installed servers (typescript, yaml, python/pyright, etc.)
    - go     # for gopls
```

## Compile-time Validation

The compiler enforces these rules at compile time:

- Agent LSP requires `engine: copilot` — any other engine causes an error unless agent integration is disabled.
- Each language entry must have a non-empty `command`.
- Each language entry must define at least one `fileExtensions` mapping.
- Language keys are case-insensitive and trimmed; duplicate keys that collapse to the same lowercase value are normalized deterministically with the lexicographically first original key winning, but should still be avoided because the result may be surprising.
