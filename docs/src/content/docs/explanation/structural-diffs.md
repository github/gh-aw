---
title: Structural Diff Evidence
description: How offline language servers turn agent workspace changes into review evidence.
---

> [!NOTE]
> **Experimental.** Structural diff configuration and evidence formats may change.

Structural diff analysis records mechanically similar edits for review. It borrows [Compose's idea of grouping concrete edit occurrences for review](https://arxiv.org/html/2612.06202v1#S4.SS1), but computes versioned fingerprints from LSP evidence rather than AST shapes and does not use an LLM to cluster groups. It is observational: results do not affect the agent's tools, model context, permissions, or safe-output authorization.

## Collection and isolation

When structural diffs are enabled under [`tools.lsp`](/gh-aw/reference/tools/#language-server-protocol-lsp), gh-aw captures bounded file snapshots around agent execution in the primary checkout. It considers Git-tracked and non-ignored untracked files in the selected languages, subject to `structural-diff.includes` and `structural-diff.excludes`. Same-content files are skipped; the analysis treats a rename as a deletion and an addition. Files that cannot be read safely or fit the capture budget can reduce coverage. Additional checkouts and changes made outside the captured execution interval are not analyzed.

The agent job screens changed files for recognizable credentials before staging and runs standard artifact secret redaction before upload. The snapshot artifact can still contain proprietary or sensitive source, including unchanged portions of changed files. Users with artifact access can download it; it has a fixed one-day retention setting. Enable the feature only when this transfer is appropriate. The structural report and Unified Agent Session use normal artifact retention. Published path IDs and fingerprints are keyed per analysis and support grouping within a run, not correlation across runs. The results contain no source text or raw symbol names. Structural diff diagnostics report only aggregate counts and fixed status messages, not source, paths, fingerprints, or server output. Snapshots describe what the agent runner observed, not an attestation of what the agent did.

A separate compiler-owned GitHub-hosted Linux job installs the built-in servers from the same registry used for native agent integration. Provisioning requires network access; server execution does not. For each backend with readable changes, analysis uses separate servers for before and after snapshots. Each server opens and closes documents over stdio; TypeScript and JavaScript share a backend. A timed-out document can be retried once in a new server per backend and snapshot side, within the analysis deadline. The servers run as non-root in separate read-only containers with bounded resources and no checkout, dependencies, plugins, or project configuration. If a server still fails, later documents on that side fall back to textual evidence when readable.

## What LSP can and cannot report

Standard [LSP](https://microsoft.github.io/language-server-protocol/) can expose document symbols, semantic tokens, selection ranges, and selected same-document references. It does not expose a complete abstract syntax tree or a stable cross-version node identity. Results vary by server and by document context; a server can support a method without providing useful evidence for an isolated file. Cross-file resolution, project-specific types, and precise rename or move detection are not guaranteed.

The report is `partial` if any evidence type is unsupported, missing, or only partially collected. A partial report can still contain symbol-backed edits from both snapshots. Roslyn, for example, provides document symbols and selection ranges for standalone C# files, but the analysis does not request semantic tokens or references in that mode. Provisioning verifies and stages Roslyn's .NET runtime dependencies for read-only use by the offline container.

For Python, Pyright analyzes `.py` and `.pyi` snapshots without a Python interpreter, project configuration, or installed project packages. It provides document symbols but does not advertise semantic tokens or selection ranges in this mode.

Java and Rust are available for native LSP and MCP, but not structural diffs. Their sources are not captured or transferred for structural analysis.

For `.md` and `.markdown`, Marksman supplies heading symbols from the document snapshot. Analysis does not follow links, load project configuration, render Markdown, or interpret fenced code as another language. Edits without usable structural evidence use textual fallback.

The pure differencer compares the frozen before and after inputs plus the collected evidence. It emits edit occurrences, coverage counters, and groups of matching structural edit fingerprints. A matching fingerprint is a review lead, not proof of semantic equivalence. When LSP evidence is missing, textual fallback is explicitly labeled and is not treated as structural evidence. The Unified Agent Session records the report provenance and coverage so consumers can distinguish no changes from incomplete analysis.

Capture accepts up to 256 KiB of UTF-8 per file side and transfers up to 4 MiB of snapshots for at most 64 files. The report is capped at 128 KiB (176 KiB with cross-run fingerprints enabled), 16 published edits per file, 384 published edits per run, and 64 groups. Reaching an edit budget preserves file observations and fingerprints; omission counts show where detail was dropped. Groups count only retained edits. A report that exceeds the intake limits is marked unavailable without affecting the rest of the session.

## Cross-run correlation

Structural analysis computes an unkeyed, versioned SHA-256 digest for each retained structural edit. `tools.lsp.structural-diff.cross-run-fingerprints: true` publishes the digest without publishing additional source or changing the existing per-analysis identifiers. Anyone who can read the structural report or Unified Agent Session can link matching digests across runs and repositories and test guesses about the underlying edit, including short literals or predictable sensitive values. Longer edits can also be guessable; digest length is not a privacy guarantee. Consider every report and session recipient before enabling this option. Leave it off (the default) when that disclosure is not acceptable. Turning it off does not remove previously stored digests.

The digest is useful for exact matches on repeated concrete edits, not for semantic grouping. It distinguishes languages, edit directions, changed fragments, and the structural shapes that LSP reports. It can conflate unrelated edits such as identical literal replacements in different functions with the same symbol kinds. Conversely, different identifiers or formatting inside changed fragments, different hunk boundaries, or differences in available LSP evidence can split equivalent migrations. Missing structural evidence yields no cross-run digest. AW emits fingerprints only; aggregation and review happen outside AW.

## References

Pantazis Deligiannis, Rahee Ghosh Peshawaria, Gabriela Martinez Sanchez, and Galen Hunt. 2026. *Compose: Orchestrating Coding Agents for Large-Scale Multi-Repository Code Migrations*. arXiv:2612.06202v1. [doi:10.48550/arXiv.2612.06202](https://doi.org/10.48550/arXiv.2612.06202). See §4.1, “Deterministic edit grouping,” and the [Compose implementation](https://github.com/microsoft/compose).
