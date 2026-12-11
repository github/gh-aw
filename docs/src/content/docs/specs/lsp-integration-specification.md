---
title: LSP Integration Specification
description: Configuration, isolation, snapshot symbol queries, and structural diff evidence in GitHub Agentic Workflows.
sidebar:
  order: 1367
---

# LSP Integration Specification

**Version**: 2.0.0<br />
**Status**: Experimental draft<br />
**Latest version**: [LSP Integration Specification](/gh-aw/specs/lsp-integration-specification/)<br />
**Editors**: GitHub Agentic Workflows maintainers

## Abstract

GitHub Agentic Workflows uses Language Server Protocol (LSP) servers for three independently selected consumers: native Copilot tools, a Model Context Protocol (MCP) symbol/refactoring service, and offline structural diff evidence. This specification defines their configuration, shared provisioning, runtime boundaries, and public data. MCP lists a bounded pre-agent snapshot, queries live symbols, and applies guarded native refactorings to the primary worktree. Structural analysis compares separate before and after snapshots and publishes bounded, non-attested observations in the Unified Agent Session (UAS).

## Status of This Document

This is a repository-maintained experimental draft, not a W3C Recommendation. Version 1.0.0 described the implementation at `ce91d6cf090`; version 1.1.0 adds the structural snapshot path filter contract; version 1.2.0 adds read-only workspace symbol search and references; version 1.3.0 adds C# structural analysis. It does not define a new runtime. Versions follow semantic versioning: breaking requirements, compatible additions, and clarifications increment the major, minor, and patch components respectively.

## Table of Contents

1. [Scope and terminology](#1-scope-and-terminology)
2. [Conformance](#2-conformance)
3. [Configuration and provisioning](#3-configuration-and-provisioning)
4. [Symbol and refactoring MCP](#4-symbol-and-refactoring-mcp)
5. [Structural analysis and publication](#5-structural-analysis-and-publication)
6. [Compliance testing](#6-compliance-testing)
7. [References](#7-references)
8. [Appendices](#8-appendices)
9. [Change log](#9-change-log)

## 1. Scope and terminology

A **consumer** is native agent LSP, symbol MCP, or structural analysis. All three can select built-in server definitions from the compiler's registry, but they do not share a running language server. The **primary checkout** is the repository checkout resolved by the compiler, not any secondary checkout. An **MCP session** is the lifetime of one backend's in-memory index, which can span agent turns but ends on backend replacement. **Structural evidence** is an observation about captured worktree state and available LSP responses, not an attestation of authorship, behavior, or semantic equivalence.

## 2. Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" are to be interpreted as described in [BCP 14](https://www.rfc-editor.org/info/bcp14) ([RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) and [RFC 8174](https://www.rfc-editor.org/rfc/rfc8174)) when, and only when, they appear in all capitals.

Sections 2–6 are normative except text explicitly marked informative. Other sections are informative. The conformance classes are the **compiler** (configuration, provisioning, and job wiring), the **MCP backend** (snapshot-backed tool and transport behavior), and the **structural producer and UAS consumer** (capture, isolation, report validation, and projection). A native engine is not required to expose any particular LSP method. A conformance claim MUST identify the class, version, and exercised profiles; it MUST NOT treat the TypeSpec compiler or a bounded model check as a runtime conformance test.

## 3. Configuration and provisioning

### 3.1. Frontmatter and migration

- **C1.** The compiler MUST accept `tools.lsp` as an object with optional `languages`, `agent`, `mcp`, `refactor`, `structural-diffs`, `structural-diff`, `servers`, and `pins`. Native LSP is enabled by default; explicit `agent: true` is deprecated, and `agent: false` still disables native LSP. Defaults are `mcp: false`, `refactor: false`, and structural diffs disabled. `refactor: true` opts in to mutations for `mcp: true`; it does not enable MCP or depend on `tools.edit`. `structural-diffs: true` enables unfiltered capture unless `structural-diff` supplies filters. The `structural-diff` object also enables capture by itself and MUST NOT be combined with `structural-diffs: false`. A native LSP configuration with no resulting servers MUST NOT require native LSP engine support. Nonempty native or MCP configuration, or enabled structural diffs, emits an experimental warning.
- **C2.** The legacy top-level `lsp` server map MUST continue to configure native LSP only. The compiler MUST reject combining it with `tools.lsp`. The `gh aw fix` migration moves the map to `tools.lsp.servers` and relies on the default native activation; it MUST NOT enable the other consumers or silently merge ambiguous declarations.
- **C3.** A server entry MUST specify a nonempty command and at least one file-extension mapping to a nonempty language ID. The schema accepts keys matching `^[a-zA-Z0-9_-]+$`; the native manager normalizes case. `args` is an optional string array and `version` an optional installation override where supported. A nonempty `servers` map with `agent: false` MUST be rejected. A native override replaces the selected native server entry with the same normalized key; it MUST NOT affect analysis or MCP.
- **C4.** The compiler MUST require Copilot for nonempty native server configuration. MCP and structural analysis MUST each require a nonempty `languages` selection drawn entirely from the corresponding column below. Selecting both applies the intersection. Structural analysis does not itself restrict the engine to Copilot; it requires activation and UAS publication and excludes work-queue participants.

| Built-in language selectors | Native Copilot | Symbol/refactoring MCP | Structural analysis |
| --- | --- | --- | --- |
| `csharp` | No | Yes | Yes |
| `javascript`, `typescript` | Yes | Yes | Yes |
| `go` | Yes | Yes | Yes |
| `markdown`, `python`, `yaml` | Yes | Yes | Yes |
| `java`, `rust` | Yes | Yes | No |

`javascript` and `typescript` share one server installation and contribute their own extension mappings. A selector without native support MUST NOT add a native server; the compiler MUST reject it unless another consumer selects it. An unknown selector fails compilation. Native custom servers are defined under `servers`, not `languages`.

### 3.2. Server selection and provisioning

**C5.** The compiler MUST use built-in registry selections for structural analysis and MCP, not native commands, arguments, extensions, or version overrides. Native Copilot receives its own `lspServers` configuration and install steps for recognized server keys; custom keys do not receive a built-in installer. Native capabilities depend on the engine and server, including whether the server offers operations that edit files. MCP guardrails do not constrain native tools.

`tools.lsp.pins` MAY override the isolated official Node image, the TypeScript language server, JDT LS, or Marksman for their applicable consumers. Overrides MUST pair a literal release with its SHA-256 (per platform for Marksman); installers MUST verify overridden downloads and MUST NOT fall back to the bundled release on failure. The image is selected by digest for both MCP and structural analysis. A JDT LS pin requires `java` in `tools.lsp.languages` and native LSP enabled; it also applies to Java MCP if enabled.

The built-in TypeScript installer MUST use the bundled npm lockfile (`typescript` 6.0.3 and `typescript-language-server` 6.1.0 at this revision), replacing only the server package pin when overridden. Markdown installation verifies the pinned Marksman binary's SHA-256 digest. Native Java installation verifies both the pinned Eclipse JDT LS and private JDK archives before extraction. Other registry entries use pinned package defaults where defined; native overrides for supported built-ins MUST pass version validation. Rust native provisioning uses the active rustup toolchain. A direct package version pin is not a claim that all transitive dependencies are locked. Provisioning can require network access; it is distinct from offline execution.

## 4. Symbol and refactoring MCP

### 4.1. Deployment and snapshot

**M1.** `mcp: true` MUST expose the compiler-owned `lsp` server through the workflow engine's standard tool transport. Engines with an MCP client receive it by default; `tools.cli-proxy: true` exposes it only as a shell wrapper. Engines without an MCP client use the compiler's automatic CLI proxy and require shell access. The server requires a Linux runner with Docker, an enabled primary checkout, and the built-in gateway container and startup command with a pinned gateway version of at least `v0.5.17`. The compiler MUST reject enclaves, known unsupported runner labels, a custom `mcp-servers.lsp` in this configuration, and an unpinned `latest` gateway. The name is not reserved by this integration when MCP is disabled. Set `agent: false` to use MCP with a non-Copilot engine; selecting MCP does not turn off the default native consumer.

**M2.** The compiler MUST capture the snapshot before agent execution. The capture MUST read selected Git-indexed paths from the primary checkout's worktree, not commit blobs, and it MUST NOT include untracked or secondary-checkout files. Capture accepts only the extensions of the selected MCP languages: C# (`.cs`), TypeScript (`.ts`, `.tsx`, `.mts`, `.cts`), JavaScript (`.js`, `.jsx`, `.mjs`, `.cjs`), Go (`.go`), Java (`.java`), Markdown (`.md`, `.markdown`), Python (`.py`, `.pyi`), Rust (`.rs`), and YAML (`.yaml`, `.yml`). A source path is checkout-relative, at most 512 UTF-16 code units, with no empty, dot-prefixed, `node_modules`, or `vendor` components (dependency names are matched case-insensitively); control characters, backslashes, and colons are rejected. Guarded reads omit links and unreadable files. Files that are not valid UTF-8, contain NUL, match credential screening, or exceed 128 KiB MUST be omitted. Capture is capped at 2,000 files and 8 MiB of serialized snapshot data, with a 15-second enumeration deadline and a one-minute capture step timeout. Capture deadline or setup failure can fail the step; there is no best-effort activation guarantee for MCP.

**M3.** The backend MUST use only the snapshot and the selected languages' packaged tooling for document-symbol queries, and only the primary checkout mount plus that tooling for workspace queries. One MCP process can start one persistent workspace session per selected backend that supports workspace queries, and each file extension belongs to exactly one backend. Go tooling is pinned gopls built before the gateway starts by the runner's trusted Go toolchain outside the checkout, with module proxy and checksum database fixed and repository environment, workspace, and toolchain settings ignored; the toolchain's `GOROOT` is mounted read-only beside it. Markdown tooling is a pinned, digest-verified Marksman release binary. YAML tooling is yaml-language-server installed from a bundled lockfile with integrity hashes and install scripts disabled; it runs with schema store, schema associations, and validation disabled and proxy variables pointing at an unroutable address, so `$schema` modelines are never fetched. The container's memory, process, and temporary-storage budgets are the sum of the selected backends' budgets. The pinned container runs non-root, with networking disabled, a read-only root and read-only snapshot, runtime scripts, and tool mounts. It has bounded processes, CPU, memory, and temporary storage. The primary checkout (`checkout.path` when set) is mounted at `/workspace` with access determined by R5; the compiler MUST reject a checkout path that is absolute, escapes the workspace, or contains unsafe characters. Workspace queries may read `tsconfig.json`/`jsconfig.json` and type declarations from that mount, but local TypeScript plug-in loading is not enabled and no repository code is executed. gopls runs with `GOPROXY=off`, `GOTOOLCHAIN=local`, `GOFLAGS`, `GOENV`, `GOWORK`, and `GOPACKAGESDRIVER` disabled, cgo disabled, and module and build caches in the container's temporary storage, so it may read `go.mod` and sources from the mount and the module cache is empty: dependencies outside the checkout are not resolved. The compiler provides a conditional cleanup step for the temporary snapshot after gateway shutdown; it does not upload that snapshot as a workflow artifact. Cleanup is not secure erasure or guaranteed after runner loss. Filtering is not a secrecy guarantee: names, paths, and locations are deliberately returned to the agent and may reappear in logs or transcripts.

C# tooling is a pinned Roslyn language server and .NET SDK, verified before gateway startup and mounted read-only. Roslyn MUST start without workspace folders. Before opening a project or document, the backend MUST confirm Roslyn requested the configuration that disables on-demand project loading, file-based programs, and automatic restore. Workspace queries use only a generated, source-only project in scratch, with no checkout project imports, package references, or analyzers. Failure to load that project MUST report the backend as unavailable.

Python tooling is pinned Pyright, installed outside the checkout after SHA-512 archive verification, offline and with install scripts disabled. Pyright may read configuration and sources from the checkout. A preloaded guard blocks subprocesses in the server and its workers, including checkout-selected interpreters. The backend opens one bounded readable source as an anchor. It retains file metadata between queries and synchronizes changed source before workspace requests. Exceeding 50,000 directory entries, 2,000 changed files, or 8 MiB of changed source MUST fail the query.

Rust tooling is the SHA-256-verified rust-analyzer `2026-11-30` Linux x64 release, installed before the gateway starts. The compiler MUST reject ARM runner labels when `rust` is selected. The server receives inline descriptions for at most eight local crate roots, no sysroot, an empty executable search path, and scratch home directories. It MUST NOT load Cargo metadata, build scripts, procedural macros, checks, project discovery, or `rust-analyzer.toml`. Startup fails beyond 50,000 directory entries, 2,000 Rust files, 1 MiB per file, or 8 MiB of source. Known files are refreshed before workspace queries; new files require a new backend session.

### 4.2. Tools, identifiers, and results

After a successful workspace query page, requesting the first page again starts a fresh query. A nonzero offset continues the preceding result set.

**M4.** The backend MUST advertise `list_symbols`, `get_symbol`, `find_symbol`, and `find_references`. It MUST advertise `refactor` only when mutations are permitted under R5. Navigation tools retain `readOnlyHint: true`; `refactor` has `readOnlyHint: false`, `destructiveHint: true`, and `idempotentHint: false`. All tools have `openWorldHint: false`. The backend MUST NOT expose arbitrary language-server commands. For `list_symbols`, the backend opens a virtual document without a workspace root, disables automatic typings acquisition, and filters out locations for other documents and ranges outside the snapshot document.

Before launching the agent, the gateway setup MUST start workspace indexing in the authenticated backend used by the agent. It calls `get_symbol` with the nil UUID, which cannot match an issued ID. The response is the normal stale-ID error, not an indexing result. Discovery connections do not index. The authenticated backend starts one persistent server per workspace-capable backend, opens bounded project anchors (at most eight), and tracks startup independently of agent queries. While a relevant backend is initializing, workspace tools and uncached snapshot lookups return an immediate, distinct retry-later tool error without issuing a query. Workspace startup failure is terminal for the backend session and does not prevent snapshot reads. Each backend has a limit of three starts per session, including on-demand restarts after a crash or a successful refactor.

`find_symbol` queries backends that can own the requested `path` and concatenates results in backend order. Terminal failures are listed under `unavailable` if at least one backend succeeds. `find_references` uses the backend that owns the symbol's file. Unsupported operations MUST return a tool error, not empty success; YAML never starts a workspace server. Marksman requires a `.git` or `.marksman.toml` root marker. Workspace queries have a 40-second tool deadline and a session limit of 128 queries. A query that exceeds its deadline keeps running; a retry with the same arguments uses the in-flight query. Workspace results MUST stay within valid source paths and ranges in the live checkout. Results are deduplicated, capped at 500, and paged by 50; references are sorted by path and position. Workspace results reflect edits made during the run, while `list_symbols` IDs can have stale ranges relative to the checkout.

*Informative (Java backend).* `lsp_mcp_java.cjs` implements the M4 tools with the pinned JDT LS and JDK. It never uses repository build files: it writes a synthetic Eclipse project to scratch that links the discovered source roots (directories that match `package` declarations) with a source-only classpath and the JRE. It disables Maven, Gradle, and annotation-processing importers, build-configuration updates, downloads, and command execution. One project indexes every root, so there is one anchor. JVM heap, metaspace, code cache, and direct memory are capped, and server state is removed when the project closes. Each project session needs about 1.3 GiB of memory, 160 MiB of scratch, and more than 64 PIDs. Unresolved risks: JDT's Gradle integration attempts one version-metadata HTTPS fetch, which network isolation blocks; Linux `noexec` scratch is unverified for the launcher's native fragment; and a default-package source at the checkout root makes the whole checkout one source root.

| Tool | Arguments (no extra keys) | Decoded success payload |
| --- | --- | --- |
| `list_symbols` | `path`, optional integer `offset` in 0–500 (default 0) | `{symbols, next_offset, truncated}` with up to 50 entries; `next_offset` is null at the end. |
| `get_symbol` | `id` | `{symbol}`, the same entry from the session index. |
| `find_symbol` | `query` (1–256 UTF-16 code units, no control characters), optional checkout-relative `path` prefix, optional integer LSP symbol `kind` in 1–26, optional integer `offset` in 0–500 | `{symbols, next_offset, truncated}` with up to 50 entries from `workspace/symbol`; entries have IDs usable with `get_symbol` and `find_references` but no `parent_id`. |
| `find_references` | `id` from `list_symbols` or `find_symbol`, optional integer `offset` in 0–500 | `{references, next_offset, truncated}` with up to 50 `{path, range}` entries from `textDocument/references`, including the declaration. |

A symbol entry has `id`, `path`, `name`, `kind`, `range`, `selectionRange`, and optionally `parent_id`. Ranges use zero-based UTF-16 positions; `name` is sliced to at most 256 UTF-16 code units. Hierarchical entries are flattened parent before child. Flat entries use the same range for both range fields. A first lookup consumes one of at most 32 indexing attempts per backend, including failed attempts. A cached document reuses its result without another attempt. Up to 500 symbols are retained per document; `truncated` signals that collection hit that cap while walking entries, not merely that another page exists. An absent path or exhausted indexing budget is an error, not an empty successful page.

**M5.** The backend MUST create random opaque UUIDs when indexing and reuse the indexed records and IDs for repeated calls in the same backend. It MUST NOT evict an issued ID during that backend's lifetime. Lookup is a map read, not reindexing. Live edits neither refresh the snapshot nor invalidate IDs. Replacement starts with an empty map; callers MUST list again after a backend restart or a new run. IDs are not stable across sessions, do not encode symbol identity, and are not authorization tokens. A fresh backend on the same run can reuse the same captured input while assigning fresh IDs.

### 4.3. Backend transport and failures

**M6.** The backend uses UTF-8, newline-delimited JSON-RPC 2.0 over stdio behind the gateway. A nonempty line can contain at most 16 KiB before its newline; an oversized or unterminated frame stops serving rather than dispatching it. Request IDs are safe integers or strings of at most 128 UTF-16 code units. Valid messages without an ID are ignored. `initialize` echoes one of `2024-11-05`, `2025-03-26`, `2025-06-18`, or `2025-11-25`, defaulting to the last version for an absent or unsupported version. It reports server `lsp`, version `1.0.0`, with tool capability. `ping` returns an empty object and `tools/list` returns the tools above.

For `tools/call`, a successful `result.content` MUST contain one text item whose `text` is serialized JSON. A tool failure MUST instead return `result.isError: true` and one plain-text diagnostic. Invalid arguments, unknown tools, unknown or stale IDs, unavailable files, indexing-limit exhaustion, and language-server failure use this tool-failure form. An unexpected internal exception uses a generic diagnostic. No `structuredContent` or typed application error code is emitted. Invalid JSON or UTF-8 produces JSON-RPC error `-32700`, and an invalid request envelope produces `-32600`, both with `id: null`; an unsupported method with a valid ID produces `-32601` with that ID. Gateway or engine wrappers are outside this backend wire contract.

### 4.4. Semantic refactoring

**R1.** `refactor` MUST support exactly three actions, with no extra arguments: `rename` (`path`, `position`, `new_name`), `move` (`path`, `range`, `destination`), and `extract` (`path`, `range`, `kind`). `kind` MUST be `function`, `method`, `variable`, or `constant`. Positions are zero-based UTF-16 in the live source, not the initial snapshot. Destination is a checkout-relative file with an existing parent directory. Extracted names are native server defaults; a subsequent rename MAY change them. The backend MUST return `{status: "not_supported"}` when no safely resolvable native action exists. Invalid requests, stale/conflicting edits, confinement failures, and server failures MUST be tool errors, not unsupported or successful mutations.

**R2.** Rename MUST use `textDocument/rename` and MUST first use `textDocument/prepareRename` when `renameProvider.prepareProvider` is true. Move/extract MUST request native `textDocument/codeAction` refactoring kinds and resolve deferred edits with `codeAction/resolve` where supported. Extraction MUST continue to later matching candidates when an earlier candidate has no allowed edit. Rust extraction MUST select the native `extract_function`, `extract_variable`, or `extract_constant` assist ID, not a localized action title. Command-bearing actions MUST NOT execute general commands. TypeScript MAY use the fixed `typescript.tsserverRequest` command with **only** `getEditsForRefactor` and arguments derived from a returned native action. `_typescript.applyRefactoring` MUST NOT run: it creates files before client-side edit validation. Conversion of native TypeScript line/offset edits to LSP ranges is protocol translation, not synthesized refactoring: newline offsets become following-line positions, and the native one-past-EOF append sentinel uses LSP's end-of-line character semantics. Other out-of-bounds positions MUST fail. Unsupported operations MUST NOT have text-rewriting fallbacks.

**R3.** Before native computation, the backend MUST capture and synchronize bounded live sources from the owning language backend (at most 50,000 directory entries, 2,000 sources, 1 MiB per source, and 8 MiB total). Before applying **any** edit it MUST validate the entire WorkspaceEdit: canonical local file URIs, enabled source paths within the primary checkout, protected paths, UTF-16 ranges, text encoding, document versions, source bytes/metadata, duplicate documents, and overlapping edits. Inserts at the same position MUST retain their original order before any replacement starting there. Hidden and dependency components, symlinks at any path component, hard links, and nonregular files MUST be rejected. `changes` and `documentChanges` MUST NOT be combined. Native file creation requires an existing parent directory and an explicit create operation followed by a text edit; resource rename/delete, overwrite options, and annotated edits are not supported.

TypeScript's edit-only move response omits new-file markers. An edit for the explicitly requested, uncaptured destination MUST become an explicit create followed by native text edits; its native zero-line/zero-offset insertion sentinel maps to the empty file's start. Other uncaptured files without native creation markers MUST fail validation.

**R4.** Application MUST stage all output before changing source and keep parent directory descriptors pinned through installation and rollback, using AW's Linux filesystem guards. Any validation/staging error MUST leave sources unchanged. The backend MUST revalidate displaced source bytes before installing replacements. An installation failure MUST roll back previously installed files; rollback failure MUST report a stop condition and retain backups. Success is `{status: "applied", files: [...]}` with checkout-relative changed paths. Filesystem-wide atomic visibility, exclusion of concurrent writers, and crash/runner-loss recovery are not guaranteed; agents MUST NOT continue editing after a reported rollback failure. After success, the backend MUST clear workspace query caches and stop the live language server so it reindexes on demand if the start budget allows. Issued snapshot IDs remain valid.

**R5.** The compiler MUST allow refactoring only when `tools.lsp.refactor: true` and independently of `tools.edit`. It MUST conservatively disable mutations when an agent filesystem policy is configured or the agent uses Cloud Hypervisor. Disablement retains a read-only live checkout mount for navigation. When refactoring is allowed, the compiler MUST mount the primary checkout read-write while retaining offline execution, a read-only root, and read-only tooling, runtime scripts, and snapshots. MCP MUST run as the non-root checkout owner, with no added capabilities. A compiler-owned read-only policy file MUST supply AW protected basenames and the selected engine's manifest basenames and path prefixes, including imported engines.

**R6.** Refactoring MUST mutate the existing primary worktree, not a detached copy, so existing patch generation, file protection, optional structural analysis, and MCP/CLI-proxy auditing observe the changes. It MUST NOT authorize remote repository writes or bypass safe-output publication policies. Agent instructions SHOULD prefer semantic refactoring for supported operations and use existing editing tools when `not_supported` is returned.

#### Language-server support (informative)

Support depends on the selected range, project coverage, and server capabilities. This table distinguishes native functionality from what can be safely applied by this bridge; it is not a promise that every declaration can be refactored.

| Integrated server | Rename | Move | Extract |
| --- | --- | --- | --- |
| TypeScript Language Server 6.1.0 / TypeScript 6.0.3 (also JavaScript) | Standard rename/prepare | Interactive native `Move to file`, including reference/import edits | Native function/constant actions via edit-only `getEditsForRefactor`; other kinds only if offered |
| gopls 0.24.0 | Standard rename/prepare | No destination-selecting move adapter; `not_supported` | Native function/method/variable/constant edits, including resolve support |
| Pyright 1.1.399 | Standard rename/prepare | `not_supported` | `not_supported`: code actions are quick fixes and organize-imports, not extraction |
| rust-analyzer 2026-11-30 | Standard rename/prepare | No destination-selecting move adapter; `not_supported` | Function/variable/constant native assist IDs with resolved edits; no distinct method adapter |
| JDT LS 1.63.0 | Standard rename/prepare within generated project roots | Native move needs additional Java-specific input; `not_supported` in this bridge | Native extraction kinds with directly returned/resolved edits; command/interactive variants are unsupported |
| Roslyn 5.15.0-1.26604.7 | Standard rename/prepare within generated source-only project | No destination-selecting move adapter; `not_supported` | Native extraction uses generic `refactor.extract`; no safely distinguishable function/method/variable/constant adapter, so `not_supported` |
| Marksman 2026-02-08 | Heading rename and Markdown link edits | `not_supported` | No function/method/variable/constant extraction |
| yaml-language-server 1.15.0 | `not_supported` | `not_supported` | `not_supported` |

Evidence: pinned [TypeScript refactor action construction](https://github.com/typescript-language-server/typescript-language-server/blob/v6.1.0/src/refactor.ts), [edit application and rename](https://github.com/typescript-language-server/typescript-language-server/blob/v6.1.0/src/lsp-server.ts), and [fixed tsserver request](https://github.com/typescript-language-server/typescript-language-server/blob/v6.1.0/src/commands/tsserverRequests.ts); [gopls transformations](https://github.com/golang/tools/blob/gopls/v0.24.0/gopls/doc/features/transformation.md) and [code-action resolution](https://github.com/golang/tools/blob/gopls/v0.24.0/gopls/internal/server/code_action.go); [Pyright advertised actions](https://github.com/microsoft/pyright/blob/1.1.399/packages/pyright-internal/src/server.ts); [rust-analyzer request handlers](https://github.com/rust-lang/rust-analyzer/blob/2026-11-30/crates/rust-analyzer/src/handlers/request.rs); [JDT extraction and move kinds](https://github.com/eclipse-jdtls/eclipse.jdt.ls/blob/v1.63.0/org.eclipse.jdt.ls.core/src/org/eclipse/jdt/ls/core/internal/JavaCodeActionKind.java); [Roslyn LSP code actions](https://github.com/dotnet/roslyn/tree/main/src/LanguageServer/Protocol/Handler/CodeActions); [Marksman capabilities](https://github.com/artempyanykh/marksman/blob/2026-02-08/Marksman/Server.fs); [YAML handlers](https://github.com/redhat-developer/yaml-language-server/blob/1.15.0/src/languageserver/handlers/languageHandlers.ts). Source inspection is not a live conformance test.

`lsp_refactor.test.cjs` covers multi-file mutation/creation, rollback, unsupported requests, stale versions/content, overlaps, boundaries, links, protection, and navigation compatibility. Its pinned TypeScript integration cases require `GH_AW_TEST_TYPESCRIPT_LSP`; the existing per-language CI driver includes them and fails rather than skips when TypeScript provisioning is required.

## 5. Structural analysis and publication

### 5.1. Collection and isolation

**S1.** When structural diffs are enabled, the compiler MUST capture before and after agent execution in the primary checkout. Unlike MCP, this includes selected tracked and non-ignored untracked files. Both captures MUST apply the same `structural-diff.includes` and `structural-diff.excludes` checkout-relative Git globs before opening source files. An empty or omitted include list admits every eligible path; exclusions take precedence. The compiler MUST reject invalid or unsupported patterns. These filters MUST NOT affect native LSP or MCP. Equal content is not a change; a rename is modeled as a deletion and an addition. Guarded capture MUST enforce 256 KiB per UTF-8 file side, at most 10,000 worktree files and 32 MiB of source per capture, and a transfer ceiling of 64 changed files and 4 MiB serialized. Selection, unsafe or unreadable files, timeouts, and budgets can reduce coverage. Capture and transfer are best effort.

**S2.** The compiler MUST route the snapshot artifact to a separate compiler-owned `ubuntu-24.04` job with `contents: read`. The job rejects authored augmentation and does not mount the project checkout, project dependencies, or configuration in its language-server containers. Analysis processes one backend at a time and reuses a server for each snapshot side for sequential document overlays with distinct URIs. Before and after overlays MUST NOT share a server. Servers start only for readable changed sides. A document timeout may restart its side's server once per backend and retry that document within the remaining analysis budget; other failures are not retried. Each non-root server communicates over stdio in a digest-pinned image with no network, a read-only root, restricted capabilities, and CPU, memory, process, and temporary storage limits. The collector uses up to 6 seconds per document side, 15 seconds for Go, TypeScript, JavaScript and Markdown, and 29 seconds for C#, whose container has larger resources for a cold .NET start. These limits draw from a 90-second analysis budget; image preparation and job timeouts are separate. Setup or analysis failures MUST NOT make structural evidence a prerequisite for the agent or its permissions. An unavailable or partial report is permitted.

**S3.** The differencer compares before/after content and available document symbols, semantic tokens, selection ranges, and selected same-document references. It MUST distinguish structural, mixed, textual, and unavailable observations. Text-only edits carry no feature evidence and MUST NOT contribute to a structural group. Reported coverage MUST describe availability, not imply that a method produced complete results or that like fingerprints establish semantic equivalence. Neither an AST nor reliable move, rename, or whole-project resolution is promised.

#### C# structural analysis

**S3a.** C# analysis runs the pinned Roslyn language server on a pinned .NET SDK, installed outside the checkout and verified before extraction. The server MUST start without workspace folders and without `--extension`. The collector MUST answer `workspace/configuration` with project loading on demand, file-based programs and automatic restore disabled. It MUST NOT open any document until the server has requested all three options; otherwise the side has error coverage. Each document is therefore a miscellaneous file with no project, package references, analyzers or source generators. Evidence comes from document symbols and selection ranges. Semantic tokens and references MUST be reported as unsupported in this mode, so a C# report with inspected files is partial.

### 5.2. Trust, bounds, and UAS

**S4.** Conclusion MUST discard agent-supplied `sdiff.*` claims and the legacy `structural_diff.*` prefix. It MUST source these events from the configured analysis artifact path, not an arbitrary matching file in agent output. Download is gated on a successful analysis job and its successful-upload output. Intake MUST reject a malformed or oversized report, including inconsistent counts, duplicate observations, or groups that do not match retained feature-backed edits on distinct paths. The analysis artifact and its intake are bounded to 128 KiB (176 KiB with cross-run fingerprints enabled), 64 observations, 16 retained edits per observation, 384 retained edits total, and 64 groups. A rejected or redacted projection MUST yield only an unavailable coverage record. Absence of observations alone does not establish absence of changes.

The UAS records are untimed with envelope provenance `component: sdiff`, `phase: conclusion`; the provenance object in coverage `data` is separate. The analysis artifact uses descriptive field names, not the compact UAS keys below.

| UAS event | Payload |
| --- | --- |
| `sdiff.observation` | Opaque `pathId`, `op`, `mode`, `fp`, retained `edits` (`op`, `fp`, `ev`, optional `xfp`), `omitted`. Only unavailable observations have a null fingerprint; they carry no edits or edit omissions. |
| `sdiff.group` | `fp`, `op`, `n` retained occurrences, and unique `pathIds` from at least two files. |
| `sdiff.coverage` | `version: 1`, `status`, and either report provenance, summary, feature coverage and optional capture counts, or `status: unavailable` with an intake `reason`. A valid report can itself have unavailable status and provenance. |

**S5.** Path IDs and existing file, edit, and group fingerprints MUST retain the versioned `p1:` and `s1:` forms derived with a per-analysis key. These identifiers support correlation within the same analysis, not across runs. The projection MUST NOT carry source text, raw paths, raw symbol names, or server output. The provenance values `source: agent-worktree-snapshots`, `analysis: isolated-lsp`, and `attested: false` identify the evidence route; they do not authenticate the contents of the agent worktree or prove who made an edit. The evidence MUST NOT authorize safe outputs or change the agent's context or permissions.

**S5a.** Analysis MUST compute the additional fingerprint on retained, feature-backed edits with a known language, regardless of publication settings. Only `tools.lsp.structural-diff.cross-run-fingerprints: true` permits publication as `crossRunFingerprint: {version: 1, sha256: "<64 lowercase hex characters>"}` in the report and as `xfp` with the same shape in conclusion. Version 1 hashes the UTF-8 bytes of compact `JSON.stringify([1, "structural-edit", languageId, [operation, shape, beforeFragment, afterFragment]])` with SHA-256, with no key or salt. The inner tuple is the existing canonical edit: the edit operation, the pair of overlapping LSP symbol-kind lists or the `"localized"` fallback, and the exact changed fragments in before/after order. Occurrence metadata (repository, path, URI, source coordinates, run and time) is not part of the tuple; identical strings occurring in the changed source itself are not scrubbed. Changes to the canonicalization or digest require a new fingerprint version. Computation and emission MUST NOT change existing fingerprints, grouping, or LSP requests. An unkeyed digest permits cross-run and cross-repository linkage and verification of guessed inputs; it is not an anonymization boundary.

### 5.3. Retention and residual exposure

**S6.** Before upload, changed-file transfer is screened for recognizable secrets and is subject to standard artifact redaction; upload requires successful capture and redaction. The raw snapshot artifact MUST specify one-day retention. The structural report and UAS use normal artifact retention. The snapshot can contain sensitive source, including unchanged portions of changed files, and is available to users authorized to download the artifact. Screening and redaction are not guarantees of confidentiality. Diagnostics expose aggregate counts and fixed statuses rather than source text or server output.

## 6. Compliance testing

Use the applicable checks for the claimed class. An implementation MUST keep the public schema, backend wire behavior, and UAS projection aligned with the documented shapes.

| ID | Requirement | Evidence in the repository |
| --- | --- | --- |
| T-LSP-001 | C1–C5: validate defaults, legacy migration, language/engine gating, and separate overrides | `pkg/workflow/lsp_config_test.go`, `lsp_validation_test.go`, `pkg/cli/codemod_lsp_test.go` |
| T-LSP-002 | M1–M3: pinned and isolated MCP wiring, feature independence, bounded tracked snapshot | `pkg/workflow/lsp_mcp_test.go`, Linux capture test in `actions/setup/js/lsp_mcp_server.test.cjs`, CLI mount selection in `mount_mcp_as_cli.test.cjs`. Set `GH_AW_TEST_MCP_CLI_DISPATCH=1` for shell dispatch through a local HTTP fixture using the real MCP backend and bridge; the bridge requires its `/tmp/gh-aw/mcp-cli-audit` directory to be writable. |
| T-LSP-003 | M4–M6: cache, pagination, stale IDs, workspace confinement, project restart, malformed arguments, and oversized frame rejection | `actions/setup/js/lsp_mcp_server.test.cjs`; the pinned-server test additionally requires `GH_AW_TEST_TYPESCRIPT_LSP_MODULES` |
| T-LSP-004 | S1–S3, S6: isolated job, per-language defaults, partial evidence, and capture/upload bounds | `pkg/workflow/compiler_lsp_structural_diffs_test.go`, `actions/setup/js/lsp_structural_analysis.test.cjs`, `lsp_structural_diff.integration.test.cjs` |
| T-LSP-005 | S4–S5: reject spoofed, inconsistent, oversized, or masked evidence; compact the accepted report | `actions/setup/js/unified_session.test.cjs`, `lsp_structural_diff.test.cjs` |

## 7. References

**Normative wire authorities:** [`main_workflow_schema.json`](https://github.com/github/gh-aw/blob/c3d204e92528824f58ce486328d26a8214992890/pkg/parser/schemas/main_workflow_schema.json) and compiler LSP validation for frontmatter; [`lsp_mcp_server.cjs`](https://github.com/github/gh-aw/blob/c3d204e92528824f58ce486328d26a8214992890/actions/setup/js/lsp_mcp_server.cjs) for MCP tool schemas and transport; [`unified_session.d.ts`](https://github.com/github/gh-aw/blob/c3d204e92528824f58ce486328d26a8214992890/actions/setup/js/types/unified_session.d.ts) (`UnifiedSessionEventDataMap`), its [generated schema](/gh-aw/schemas/unified-session.schema.json), and [`structural_diff_session.cjs`](https://github.com/github/gh-aw/blob/c3d204e92528824f58ce486328d26a8214992890/actions/setup/js/structural_diff_session.cjs) for UAS payloads and intake.

**Informative:** [Language Server Protocol](https://microsoft.github.io/language-server-protocol/), [Model Context Protocol](https://modelcontextprotocol.io/specification/2025-11-25), and [Structural diff evidence](/gh-aw/explanation/structural-diffs/).

## 8. Appendices

### A. Examples

```aw wrap
---
engine: claude
tools:
  lsp:
    languages: [typescript, javascript]
    agent: false
    mcp: true
---
```

The agent can list snapshots of supported files, resolve returned IDs, search workspace symbols, and find references in the live checkout. It gets no source mutations, native LSP, or structural evidence from this declaration. Set `tools.lsp.refactor: true` to opt in to guarded source mutations.

This backend exchange illustrates the two layers of a failed lookup. The JSON-RPC call succeeds in returning an MCP tool failure; the diagnostic is not nested JSON:

```jsonl
{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"get_symbol","arguments":{"id":"01234567-1234-4321-8123-0123456789ab"}}}
{"jsonrpc":"2.0","id":9,"result":{"isError":true,"content":[{"type":"text","text":"Unknown or stale symbol ID; call list_symbols or find_symbol again"}]}}
```

### B. Model mapping and validation

`lsp-integration-specification.tsp` is a checked projection, not a generated replacement for the authorities in §7. `LspFrontmatter` models only the LSP portions of the public frontmatter. `ToolsCallRequest` and reply models represent MCP stdio envelopes, not HTTP endpoints; `ListSymbolsResult` and `GetSymbolResult` are the decoded success text. `StructuralDiffEvent` maps the event discriminant and `data`, not the surrounding UAS envelope or analysis artifact. Consumer-gating rules, JavaScript UTF-16 length checks, exact argument keys, minimum map size, ordering and uniqueness, and cross-event validation remain runtime constraints.

Compile the projection and check the finite model from the repository root using TypeSpec 1.17.0, Java 21, and the repository's verified TLA+ Tools 1.7.4:

```bash
tsp compile docs/src/content/docs/specs/lsp-integration-specification.tsp --no-emit
model=specs/lsp-integration/LspIntegration
states="$(mktemp -d "$TMPDIR/gh-aw-lsp-tlc.XXXXXX")"
"$JAVA_BIN" -cp "$TLA2TOOLS_JAR" tla2sany.SANY "$model.tla"
"$JAVA_BIN" -cp "$TLA2TOOLS_JAR" tlc2.TLC -workers 2 \
  -config "$model.cfg" -metadir "$states" "$model.tla"
```

See `.github/aw/tla.md` for installing the pinned validator. `LspIntegration.tla` maps consumer flags to `resolveLSPToolConfig`; `List`, `Get`, and `StartSession` abstract `createSymbolSession` and its cache and ID map; `Intake` and `Missing` abstract conclusion's trusted artifact route, size, validation and redaction gates, and spoof filtering. The TLC configuration explores all flag combinations in an eligible workflow, two files, two backend instances, two snapshot values, and report sizes below, at, and above an abstract budget. It checks `ConsumerGates` and `IndependentConsumers`, `IdScope` and `StableIdsAndSnapshot`, and `TrustedBoundedEvidence`, in addition to type invariants.

The model assumes compiler-admitted flags, distinct IDs (abstract tuples, not UUID generation), and correctly evaluated provenance, validity, and redaction predicates. It does not model `find_symbol` or `find_references`. It models one successful index entry per file and no retries, pagination, or transport/resource exhaustion. Restart can keep the old snapshot; a new capture can select the current live value. An agent claim is dropped without affecting the trusted intake slot. This checks logical separation and safety, not job ordering, runner/container security, redaction efficacy, cryptographic properties, or liveness. There is no fairness or guaranteed progress: publication and indexing can fail or never occur. An exhausted finite exploration is not proof of the implementation.

## 9. Change log

| Version | Change |
| --- | --- |
| 2.0.0 | Add source-mutating `refactor`, native-operation support evidence, transactional edit validation, writable-worktree security requirements, and conservative filesystem-policy enforcement. |
| 1.3.0 | Add C# (Roslyn) structural analysis without a native server; see [C# structural analysis](#c-structural-analysis). |
| 1.2.0 | Relax M4 to allow `find_symbol` (`workspace/symbol`) and `find_references` (`textDocument/references`) over a read-only checkout mount, with eager server startup. |
| 1.1.0 | Add checkout-relative include and exclude globs for structural snapshot capture. |
| 1.0.0 | Initial experimental specification of the three consumers, TypeSpec contract, and bounded TLA+ model. |
