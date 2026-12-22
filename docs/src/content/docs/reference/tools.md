---
title: Tools
description: Configure GitHub API tools, browser automation, and AI capabilities available to your agentic workflows, including GitHub tools and custom MCP servers.
sidebar:
  order: 700
---

[Tools](/gh-aw/reference/glossary/#tools) are defined in the frontmatter to specify which GitHub API calls, browser automation, and AI capabilities are available to your workflow:

```yaml wrap
tools:
  edit:
  bash: true
```

Some tools are available by default. All tools declared in imported components are merged into the final workflow.

## Built-in Tools

### Edit Tool (`edit:`)

Allows file editing in the GitHub Actions workspace.

```yaml wrap
tools:
  edit:
```

### GitHub Tools (`github:`)

Configure GitHub API operations including toolsets, remote/local modes, and authentication.

```yaml wrap
tools:
  github:
    toolsets: [repos, issues]
```

See **[GitHub Tools Reference](/gh-aw/reference/github-tools/)** for complete configuration options.

### Linear Tools (`linear:`)

Linear is configured through an imported connector, not a built-in toolset. Import `.github/workflows/connectors/linear.md`, grant exact resources, and select `tools.linear: [get-issue]` or the reviewed hosted MCP registration. See [Connectors](/gh-aw/reference/connectors/#linear).

### Jira connector

Import `.github/workflows/connectors/jira.md` and select `tools.jira: [personal]` or `[service-account]` with explicit grants. The former `auth`/`allowed` built-in configuration is no longer supported. See the [Jira connector reference](/gh-aw/reference/connectors/#jira).

### Bash Tool (`bash:`)

Enables shell command execution in the workspace. Defaults to safe commands (`echo`, `printf`, `ls`, `pwd`, `cat`, `head`, `tail`, `grep`, `wc`, `sort`, `uniq`, `date`, `yq`).

```yaml wrap
tools:
  bash:                              # Default safe commands
  bash: []                           # Disable all commands
  bash: ["echo", "ls", "git status"] # Specific commands only
  bash: [":*"]                       # All commands (use with caution)
```

Use wildcards like `git:*` for command families or `:*` for unrestricted access.

With Pi and a restricted Bash allowlist, operators such as `|`, `&`, `;`, and `>` inside literal single- or double-quoted arguments are treated as argument text. Each command in a real pipeline or chain is checked separately. Here-documents (`<<EOF`, `<<'EOF'`, and `<<-EOF`) are unsupported and denied even when the receiving command is allowlisted.

In Copilot CLI mode, `command:*` permits any arguments to that command. For recognized command families, `:*` can also follow a recognized first-level subcommand, as in `git status:*` or `npm test:*`. The compiler does not verify whether a subcommand is recognized, so check that the pattern works in Copilot CLI. It is not a general argument wildcard: forms such as `node --test:*`, `node scripts/test.mjs:*`, and `npm run test:file:*` do not match the intended invocations. The compiler warns about these forms without broadening the grant. For a narrow grant, list explicit command invocations without `:*`, such as `node --test test/a.test.mjs`.

With Copilot SDK mode and a restricted Bash allowlist, requests must include the complete command text. Command and process substitutions, arithmetic expansions (`$((...))` and `$[...]`), and here-documents are denied. Simple variable expansions remain supported; braced parameter expansions are limited to variable names and `-`, `:-`, `+`, or `:+` default/alternate forms, which may nest. Parameter transformations, indirection, array subscripts, and substring offsets are denied. Line continuations (`\` before a newline) join adjacent text as in Bash, and leading `NAME=value` assignments are split with Bash quoting rules before the command name is checked; assignment values containing unquoted redirection or control characters, or special parameters such as `$?`, are denied.

### Web Tools

Enable web content fetching and search capabilities:

```yaml wrap
tools:
  web-fetch:   # Fetch web content
  web-search:  # Search the web (engine-dependent)
```

Engine behavior differs:

- **Claude**: Web search is off by default and enabled only when `web-search:` is declared.
- **Codex**: Enabled when either `web-search:` or `web-fetch:` is declared; the two cannot be disabled independently. With neither, Codex runs with `-c web_search="disabled"`. Use `network.hosted-web` to restrict hosted retrieval.
- **Copilot**: Both CLI and SDK always run in offline BYOK mode. `web-fetch:` enables the built-in MCP server, not a native tool. Compilation still rejects `web-search:`.
- **Gemini** and **Pi**: No built-in web search. `web-search:` has no effect and `gh aw compile` prints a warning.

For built-in engines and the Goose and OpenCode samples, `web-fetch:` exposes the `web_fetch` MCP tool alongside any available native fetch tool. Custom engines can opt in using a compatible MCP adapter. The agent launches the stateless server inside AWF. Claude on Anthropic inference, Codex, and Gemini use native fetch alone when AWF is disabled; the other fallback-enabled engines require AWF. The fallback sends only HTTP(S) GET requests, checks redirects through the firewall, and does not add destinations to `network.allowed`. The tool returns bounded, paginated text and does not perform web search.

Copilot, Gemini, and Pi need a separate MCP server for search. See [Using Web Search](/gh-aw/reference/web-search/).

### Playwright Tool (`playwright:`)

Configure Playwright for browser automation and testing:

```yaml wrap
tools:
  playwright:
    version: "1.56.1"  # Optional: specify version
```

See the **[Playwright Reference](/gh-aw/reference/playwright/)** for full configuration, network access, and browser support.

### Cache Memory (`cache-memory:`)

Persistent memory storage across workflow runs for trends and historical data.

```yaml wrap
tools:
  cache-memory:
```

See the **[Cache Memory Reference](/gh-aw/reference/cache-memory/)** for full configuration and examples.

### Drive Memory (`drive-memory:`) — Private Preview

An experimental, feature-gated GitHub Drives integration. Do not configure it unless GitHub has enrolled the repository in the private preview. See the [Drive Memory Reference](/gh-aw/experimental/drive-memory/).

### Repo Memory (`repo-memory:`)

Repository memory that persists across executions.

```yaml wrap
tools:
  repo-memory:
```

See the **[Repo Memory Reference](/gh-aw/reference/repo-memory/)** for full configuration and examples.

### QMD Documentation Search — Experimental

Import a shared workflow to configure [QMD Documentation Search](/gh-aw/experimental/qmd/), including its MCP server, indexing job, and cache-memory. See the [example shared workflow](/gh-aw/experimental/qmd/#example-shared-workflow).

### Introspection on Agentic Workflows (`agentic-workflows:`)

Provides workflow introspection, log analysis, and debugging tools. Requires `actions: read` permission:

```yaml wrap
permissions:
  actions: read
tools:
  agentic-workflows:
```

See [GH-AW as an MCP Server](/gh-aw/reference/gh-aw-as-mcp-server/) for available operations.

The built-in container runs as the runner's UID and GID unless a container user is configured, so downloaded logs stay runner-owned and the post-agent secret-redaction step can read them. Redaction failures still remove unsanitized sources and fail the step.

The `compile` tool is read-only (`--no-emit`) by default. Remote imports and nested includes must already be cached; container validation does not pull missing Docker images. Workflow-writing tools (`add`, `update`, `fix`), emitted or dry-run compilation, and external scanners require opt-in at server startup:

```aw wrap
tools:
  agentic-workflows:
    allow-write-tools: true
```

This sets `--allow-write-tools` while preserving actor validation. It permits local workflow modifications and compiler scanner execution, not additional GitHub permissions or workflow dispatch. Enable it only for trusted clients and workflow sources.

### MCP CLI Mounting (`cli-proxy:`)

Set `tools.cli-proxy: true` to mount each user-facing MCP server as a standalone CLI tool on `PATH`, so the agent can invoke it from shell instead of through the MCP protocol:

```yaml wrap
tools:
  cli-proxy: true
```

With CLI mounting enabled, workflow-accessible servers such as `safeoutputs` and `mcpscripts` are wrapped as executables:

```bash
safeoutputs add_comment '{"item_number":42,"body":"### Result\n\nIt\u0027s ready.\nQuoted text: \"hello\".\nLiteral path: C:\\temp\\file.txt"}'
mcpscripts mcpscripts-gh --args "issue list --limit 5"
```

For `add_comment`, use `item_number`, not `issue_number` (schema validation strips the latter). Pass safe-output arguments as one single-quoted JSON object, encoding newlines as `\n`, double quotes as `\"`, backslashes as `\\`, and apostrophes as `\u0027`. Stdin also works: `safeoutputs <tool_name> .` reads a complete JSON object from stdin.

CLI mounting only changes the agent-facing interface: mounted servers leave the MCP tool list, which can reduce token use from large tool schemas. Defaults to `false`.

CLI mounting and `gh-proxy` mode both require shell access. If `tools.bash` is disabled (`bash: false` or `bash: []`), `cli-proxy: true` and `tools.github.mode: gh-proxy` are rejected at compile time, and strict mode requires `cli-proxy: false` to be set explicitly:

```yaml wrap
tools:
  bash: false
  cli-proxy: false
  github:
    mode: local
```

With `cli-proxy: false` and an MCP-backed GitHub mode (`local` or `remote`), servers such as `safeoutputs` stay on the MCP protocol and CLI instructions are omitted from the prompt. Run `gh aw fix` to add the explicit setting to existing workflows.

### Language Server Protocol (LSP)

> [!NOTE]
> **Experimental.** LSP configuration, semantic MCP tools, and structural diffs may change. The compiler warns when a workflow enables LSP.

Configure `tools.lsp` for native agent tools, symbol MCP, or structural diffs. `tools.lsp.languages` selects built-in servers and installs them automatically. Native LSP is enabled by default and requires the Copilot engine. Omit the deprecated `agent: true` to keep that default, or set `agent: false` to disable native LSP.

```aw wrap
engine: copilot
tools:
  lsp:
    languages: [go]
```

| Language selector | Server | File extensions | Native Copilot | MCP | Structural diffs |
|---|---|---|---|---|---|
| `csharp` | Roslyn | `.cs` | No | Yes | Yes |
| `go` | gopls | `.go` | Yes | Yes | Yes |
| `java` | Eclipse JDT LS | `.java` | Yes | Yes | No |
| `javascript` | TypeScript Language Server | `.js`, `.jsx`, `.mjs`, `.cjs` | Yes | Yes | Yes |
| `markdown` | Marksman | `.md`, `.markdown` | Yes | Yes | Yes |
| `python` | Pyright | `.py`, `.pyi` | Yes | Yes | Yes |
| `rust` | rust-analyzer | `.rs` | Yes | Yes | No |
| `typescript` | TypeScript Language Server | `.ts`, `.tsx`, `.mts`, `.cts` | Yes | Yes | Yes |
| `yaml` | YAML Language Server | `.yaml`, `.yml` | Yes | Document symbols only | Yes |

JavaScript and TypeScript share an installation from the bundled npm lockfile. Native Rust LSP uses the runner's `rustup` toolchain; MCP provisions its own pinned rust-analyzer release. The built-in `bash`, `php`, and `ruby` selectors are not supported.

On Linux x64 and ARM64, `java` installs the [Eclipse JDT LS 1.63.0 milestone](https://download.eclipse.org/jdtls/milestones/1.63.0/) (EPL-2.0) and [Temurin JDK 25.0.5.1+2](https://github.com/adoptium/temurin25-binaries/releases/tag/jdk-25.0.5.1%2B2) (GPL-2.0 with the Classpath Exception). The installer verifies both archives against bundled SHA-256 pins before extraction. The JDK is private to the server; it does not change the workflow's `JAVA_HOME` or `runtimes.java`. Use a custom Java server command if you need to supply launch arguments or a different version.

Markdown defaults to the [MIT-licensed Marksman release `2026-02-08`](https://github.com/artempyanykh/marksman/releases/tag/2026-02-08). The compiler verifies the binary's SHA-256 digest before installing it at runtime. The installer supports glibc Linux and macOS on x64 and ARM64, including Linux under WSL. No .NET SDK is required, but the native agent environment must provide the system libraries Marksman uses, including ICU on Linux.

`csharp` installs the [Roslyn language server](https://github.com/dotnet/roslyn) `5.15.0-1.26604.7` on the .NET SDK `10.0.404`, both verified against bundled digests. Select it with structural diffs, `mcp: true`, or both; it is not available through native agent LSP. Structural analysis opens each changed C# file by itself without loading projects, restoring packages, or running MSBuild, analyzers, or source generators. It uses document symbols and selection ranges, not semantic tokens or references.

Structural diffs are off by default and work independently of native engine LSP support. Enable them with `structural-diff` or the unfiltered shorthand `structural-diffs: true`. When enabled, every entry in `tools.lsp.languages` must support isolated structural analysis.

```aw wrap
tools:
  lsp:
    languages: [go, typescript, javascript, yaml]
    agent: false
    structural-diff:
      includes: ["src/**", "internal/**"]
      excludes: ["**/generated/**", "**/*.generated.ts"]
```

Filters apply before either capture reads source. An omitted or empty `includes` list selects all eligible files; any `excludes` match takes precedence. These filters do not affect native LSP or the read-only MCP snapshot. Do not combine `structural-diff` with `structural-diffs: false`.

Set `structural-diff.cross-run-fingerprints: true` to publish an additional versioned SHA-256 digest on retained structural edits. It defaults to `false`. The digest enables cross-run and cross-repository correlation and can confirm guesses about changed source; enable it only when that linkage is acceptable.

Use case-sensitive Git path globs relative to the primary checkout, with `/` separators and no leading `./`. `*` matches within one path segment; a whole-segment `**` matches recursively. A literal directory path selects its descendants. Negation (`!`), `?`, character classes, brace expansion, and Actions expressions are not supported. Quote patterns that start with `*` in YAML.

Use `tools.lsp.servers` to override native server commands, arguments, supported versions, and file extension mappings, or to declare a custom native server that you install in `pre-agent-steps`. Structural analysis and MCP do not read `servers`. For example, to use Java natively while collecting structural diffs for other languages, declare Java under `servers` instead of `languages`.

Run `gh aw fix` to migrate a legacy top-level `lsp` map to `tools.lsp.servers`. Migration keeps native access and does not enable MCP or structural diffs. Both forms cannot be used in the same workflow.

Use `tools.lsp.pins` to update the built-in assets below. Omitting a pin keeps the bundled default. Each override requires a literal `version` and an independently verified `sha256` (64 lowercase hexadecimal characters without a `sha256:` prefix). Select the corresponding server in `languages` or enable the corresponding image consumer.

| Pin | `version` | `sha256` | Applies to |
| --- | --- | --- | --- |
| `image` | Official `node` image tag, such as `24-bookworm-slim` | Image or multi-platform index digest | Symbol MCP and structural analysis |
| `typescript` | Exact `typescript-language-server` npm version, such as `6.1.0` | npm tarball digest | Native LSP, symbol MCP, and structural analysis for TypeScript and JavaScript |
| `java` | JDT LS milestone with build timestamp, such as `1.63.0-202610191322` | JDT LS archive digest | Requires `java` in `languages` and native LSP enabled; also applies to Java MCP if enabled |
| `markdown` | Marksman release date, such as `2026-02-08` | Map of binary digests keyed by `linux-x64`, `linux-arm64`, or `macos` | Native Markdown LSP, symbol MCP, and structural analysis |

For Marksman, provide a digest for each platform the workflow runs on. The TypeScript SDK and Java JDK remain on their bundled pins. Use compatible releases from trusted publishers; pinning a digest verifies the downloaded bytes, not their behavior.

See [Structural diff evidence](/gh-aw/explanation/structural-diffs/) for runner requirements, data handling, and coverage.

#### Symbol and refactoring MCP (`tools.lsp.mcp`)

Set `mcp: true` to expose the read-only `lsp` MCP server. It is off by default and does not enable native agent LSP or structural diffs. It uses the workflow engine's standard MCP transport and requires a Linux runner with Docker, a primary repository checkout, and the built-in MCP Gateway (v0.5.17 or newer). Enclaves are not supported. Set `agent: false` on non-Copilot engines to disable the default native LSP consumer.

Engines with an MCP client use `lsp` directly by default. With `tools.cli-proxy: true`, the server is exposed as an executable `lsp` shell wrapper on `PATH` instead. Engines without an MCP client, such as Aider and LangGraph, automatically use this proxy and require shell access. Run `lsp --help` for the backend's tool names, or `lsp list_symbols --path src/example.ts`. The compiler adds `lsp:*` to restricted Bash allowlists on engines that support them.

```aw wrap
tools:
  lsp:
    languages: [typescript, javascript]
    agent: false
    mcp: true
```

`list_symbols` takes a checkout-relative `path` and an optional `offset`. It returns up to 50 symbols per page with their names, kinds, zero-based UTF-16 ranges, opaque IDs, and parent IDs when available. Follow `next_offset` to continue; `truncated` indicates that the 500-symbol document limit was reached. `get_symbol` takes an `id` returned by `list_symbols` or `find_symbol` and resolves it to the same location.

`find_symbol` searches the whole checkout by name (`workspace/symbol`). It takes a `query`, an optional checkout-relative `path` prefix, an optional LSP symbol `kind`, and an optional `offset`. `find_references` takes a symbol `id` and an optional `offset`, and returns `{path, range}` locations across files (`textDocument/references`). Both return up to 50 results per page, capped at 500. A nonzero `offset` continues the preceding result set; a new first-page request refreshes it from the checkout.

The gateway starts workspace indexing in the agent's MCP session before launching the agent, including when it uses the CLI proxy. If a needed backend is still initializing, the tool returns immediately with an error asking the agent to wait a few seconds and retry the same call. An uncached `list_symbols` call also waits this way to avoid competing with startup, but workspace failure does not prevent snapshot reads. This initialization error is distinct from an unavailable backend and from an already-running query that exceeds the 40-second tool deadline.

IDs remain valid across agent turns served by the same MCP backend session. If the backend reconnects or restarts, or a new run starts, list symbols again; old IDs return an error. `list_symbols` locations refer to a snapshot taken before the agent starts and do not reflect edits made during the run. `find_symbol` and `find_references` read the live checkout, so they see edits; ranges from `list_symbols` IDs can be stale relative to it.

Set `tools.lsp.refactor: true` alongside `tools.lsp.mcp: true` to allow `refactor` to change source in the primary worktree using native language-server edits. Refactoring is off by default and independent of `tools.edit`. Use live source positions, not stale snapshot ranges. All paths are checkout-relative and positions are zero-based UTF-16.

| Action | Required arguments |
| --- | --- |
| `rename` | `action`, `path`, `position: {line, character}`, `new_name` |
| `move` | `action`, `path`, `range: {start, end}`, `destination` (file path) |
| `extract` | `action`, `path`, `range`, `kind` (`function`, `method`, `variable`, or `constant`) |

Success is `{status: "applied", files: [...]}`. `{status: "not_supported"}` means the server offers no safe native operation for that selection; continue with existing editing tools. Extracted names are chosen by the server; use semantic rename afterward if needed. No formatting, diagnostics, inline, change-signature, or general command tool is added.

The checkout is mounted read-write only when refactoring is allowed; snapshots, tooling, runtime scripts, and the container root remain read-only and networking remains disabled. The compiler runs MCP as the non-root checkout owner. Source-only confinement rejects hidden/dependency paths, symbolic links (including parent directories), hard links, protected filenames, and protected engine instruction paths. Multi-file edits are validated before staging, checked for stale versions/content and overlaps, then installed with rollback on an application failure. New destination files require an existing parent directory. Filesystem-wide atomic visibility and recovery after process or runner loss are not guaranteed; transaction backups must be inspected if rollback fails. Post-commit cleanup or server-shutdown errors explicitly report that edits were applied; inspect the diff before retrying. A configured agent filesystem policy or the Cloud Hypervisor runtime keeps LSP MCP read-only, even with refactoring enabled in frontmatter.

Mutations use the same worktree as ordinary agent edits, so existing patch tracking, safe-output file policies, and optional structural-diff capture see them. MCP transport and CLI-proxy auditing record the `refactor` invocation and its changed-file result. This grants no GitHub API writes; publishing still requires safe outputs.

C#, JavaScript, TypeScript, Go, Java, Markdown, Python, Rust, and YAML are supported; select any combination that your runner supports. Native `servers` overrides are never used by MCP. `list_symbols` indexes individual snapshot files without repository configs. Workspace queries read language configuration and sources from the live checkout, without plug-ins or network access, and return only source locations of the selected languages inside the checkout. Go uses a pinned gopls built by the runner's Go toolchain before the agent starts; module dependencies are not downloaded, so symbols from dependencies outside the checkout are not resolved. Markdown uses pinned Marksman: workspace queries need a `.git` directory or `.marksman.toml` at the checkout root, and `find_references` returns links to a heading. YAML uses pinned yaml-language-server with schema fetching and validation disabled; it supports only `list_symbols` and `get_symbol`, and `find_symbol` and `find_references` return a "not supported for yaml files" error. `find_symbol` searches selected backends that support workspace queries and reports any language whose server failed under `unavailable`. The server cannot run arbitrary commands; only guarded native refactoring can edit source. The snapshot contains only tracked source files from the primary checkout and skips hidden paths, dependency folders, links, files over 128 KiB, and content that matches secret screening. It is limited to 2,000 files or 8 MiB, and a backend session can attempt to index at most 32 documents and run at most 128 workspace queries across languages.

For C# MCP workspace queries, Roslyn uses the pinned .NET SDK and a generated project containing up to 5,000 source files. It doesn't load checkout projects, restore packages, or run analyzers or source generators. Package types and generated code are not resolved, and duplicate type names across checkout projects may conflict.

Java uses the pinned JDT LS and private JDK. The MCP backend indexes source roots through a synthetic project without importing repository builds or running annotation processors.

Python uses pinned, integrity-verified Pyright with subprocesses disabled. It retains only file metadata between queries and reads edits from the live checkout. A query fails if synchronization exceeds 50,000 directory entries, 2,000 changed files, or 8 MiB of changed source.

Rust uses a SHA-256-pinned rust-analyzer release on Linux x64 runners. It indexes up to eight local crate roots from a fixed inline project and waits for the crate graph to load before serving workspace queries. It does not load Cargo metadata, build scripts, procedural macros, checks, or `rust-analyzer.toml`. Standard-library, dependency, and cross-crate resolution are not available. New Rust files appear in workspace queries only after the MCP server restarts.

## Tool Timeout Configuration

### Tool Operation Timeout (`tools.timeout`)

Sets the per-operation timeout in seconds when supported by the engine. Claude and Codex default to 60 seconds. For Codex, this configures native MCP tool calls, not shell-command duration. Pi does not apply `tools.timeout` to shell commands. Use `timeout-minutes` for the overall execution limit.

```yaml wrap
tools:
  timeout: 120   # seconds
```

### MCP Server Startup Timeout (`tools.startup-timeout`)

Sets the timeout in seconds for MCP server initialization. Default is 120 seconds.

```yaml wrap
tools:
  startup-timeout: 60   # seconds
```

Both fields accept integers or GitHub Actions expressions, so `workflow_call` workflows can parameterize them:

```yaml wrap
tools:
  timeout: ${{ inputs.tool-timeout }}
  startup-timeout: ${{ inputs.startup-timeout }}
```

> [!NOTE]
> Expressions resolve before execution, and Codex converts them to numeric TOML settings without falling back to defaults. An explicit per-server timeout in `engine.config` takes precedence over `tools.timeout` or `tools.startup-timeout`.

## Custom MCP Servers (`mcp-servers:`)

Integrate custom Model Context Protocol servers for third-party services:

```yaml wrap
mcp-servers:
  slack:
    command: "npx"
    args: ["-y", "@slack/mcp-server"]
    env:
      SLACK_BOT_TOKEN: "${{ secrets.SLACK_BOT_TOKEN }}"
    allowed: ["send_message", "get_channel_history"]
```

**Options**: `command` + `args` (process-based), `container` (Docker image), `url` + `headers` (HTTP endpoint), `ca-cert-file` (per-server HTTPS CA trust), `registry` (MCP registry URI), `env` (environment variables), `allowed` (tool restrictions), `required` (startup criticality). See [MCPs Guide](/gh-aw/guides/mcps/) for setup.

The compiler rejects reserved JavaScript property names such as `__proto__`, `constructor`, `prototype`, and `toString` as server names, including in imported configurations.

### Custom CA Certificates

`ca-cert-file` adds PEM CA certificates to system trust for one custom HTTPS MCP server; other servers and model-provider connections keep their trust. Certificate and hostname verification stay enabled. Requires MCP Gateway v0.4.35 or later.

```yaml wrap
mcp-servers:
  internal:
    type: http
    url: https://mcp.internal.example/mcp
    ca-cert-file: .github/certs/internal-ca.pem
```

The path is relative to `GITHUB_WORKSPACE` or an absolute Linux host path. For a custom checkout path such as `checkout: { path: target }`, include that directory (`target/.github/certs/internal-ca.pem`). The `${{ github.workspace }}/` and `${{ runner.temp }}/` prefixes are also supported. Paths may contain letters, digits, spaces, `_`, `.`, `/`, and `-`; traversal and other expressions are rejected. The file must exist and be readable before the **Start MCP Gateway** step. The gateway mounts only that file, read-only, even when `sandbox.mcp.mounts` overrides the defaults.

To provision PEM content from a secret, write it to a file in a reviewed setup step and reference that path:

```yaml wrap
steps:
  - name: Provision MCP CA
    env:
      MCP_CA_PEM: ${{ secrets.MCP_CA_PEM }}
    run: |
      umask 077
      printf '%s\n' "$MCP_CA_PEM" > "$RUNNER_TEMP/internal-ca.pem"
```

Do not put a private key in this file. Missing or unreadable files fail startup; malformed PEM or files without valid CA certificates are rejected without printing certificate contents. `ca-cert-file` is not supported for stdio servers or plain HTTP URLs, and `gh aw mcp inspect` reports it as unsupported. It does not replace the model-provider `sandbox.agent.ca-cert` setting.

### Required Field

By default every MCP server is startup-critical: if it can't be reached, the workflow fails. Set `required: false` to make a server best-effort; an unreachable server then logs a warning and is skipped:

```yaml wrap
mcp-servers:
  datadog:
    type: http
    url: "https://mcp.datadoghq.com/api/unstable/mcp-server/mcp"
    required: false
```

Use this for optional integrations so transient outages don't block other servers. At least one server must still connect for startup to proceed.

### Registry Field

The `registry` field records a server's source URI in an MCP registry. It is informational only: gh-aw does not enforce registry usage or change execution. It works with stdio and HTTP servers:

```yaml wrap
mcp-servers:
  filesystem:
    registry: "https://api.mcp.github.com/v0/servers/modelcontextprotocol/filesystem"
    command: "npx"
    args: ["-y", "@modelcontextprotocol/server-filesystem"]
```

## Learn More

See [GitHub Tools](/gh-aw/reference/github-tools/), [Playwright](/gh-aw/reference/playwright/), [Cache Memory](/gh-aw/reference/cache-memory/), [Repo Memory](/gh-aw/reference/repo-memory/), [MCP Scripts](/gh-aw/reference/mcp-scripts/), and [MCPs](/gh-aw/guides/mcps/).
