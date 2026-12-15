# ADR-88836: Derive Import Prompt Projections from One Ordered Accumulator

**Date:** 2026-12-15
**Status:** Draft
**Deciders:** @rabeckett (PR author)
**PR:** [#88836](https://github.com/github/gh-aw/pull/88836)
**Related issue:** [#88832](https://github.com/github/gh-aw/issues/88832)

## Context

The parser's `importAccumulator` (`pkg/parser/import_accumulator.go`) stored each prompt contribution in three forms: the ordered `promptImports` entries, a separate `importPaths` slice, and a separate `markdownBuilder`. Each import handler had to write the same contribution to more than one of these fields. Runtime and inline branches in `pkg/parser/import_bfs.go` (`handleAgentImportItem`) and `pkg/parser/import_extract_frontmatter.go` (`trackRuntimeOrInlineImport`) each repeated paired writes, which gives 4 synchronization sites across two handlers.

The duplicated mutable state exists before `ImportsResult` is built, so every new import handler must keep the projections in step with `promptImports`. The compiler consumes both forms. `ImportPaths` and `MergedMarkdown` are used for compile-time inlining and the legacy fallback in `pkg/workflow/compiler_orchestrator_tools.go` and `pkg/workflow/compiler_yaml_prompt.go`. The ordered `PromptImports` drive interleaved prompt rendering in `pkg/workflow/compiler_yaml_prompt.go`. Both forms have real consumers, so the projections cannot simply be deleted in this change. The linked issue (#88832) identifies the duplication as the target.

## Decision

Make `promptImports` the sole prompt-contribution state in `importAccumulator`:

1. Each import handler appends one `PromptImportEntry`, either `{ImportPath: ...}` for runtime imports or `{Markdown: ...}` for inline imports. The `importPaths` and `markdownBuilder` fields are removed.
2. `toImportsResult` derives `ImportPaths` from the non-empty `ImportPath` entries, in order, and derives `MergedMarkdown` from the `Markdown` entries through `appendMarkdownWithSeparator`, which moves to `import_accumulator.go`.
3. The public `ImportsResult` shape is unchanged. Prompt order, Markdown separators, nil `ImportPaths` for empty input, and empty `MergedMarkdown` are preserved, so the compiler's legacy fallback is unchanged.

Evidence: the diff removes two accumulator fields and four paired-write sites (`import_bfs.go`, `import_extract_frontmatter.go`). `toImportsResult` in `import_accumulator.go` now builds both projections. The regression test `TestImportsResultPromptProjections` in `pkg/parser/import_bfs_test.go` covers mixed standard and agent imports, runtime and substituted entries, and empty Markdown. The existing `connector_documentation_test.go` now reads results via `toImportsResult`.

## Alternatives Considered

1. **Delete the `ImportPaths` and `MergedMarkdown` projections and have compiler consumers derive them.** Rejected for this change. `compiler_orchestrator_tools.go` and `compiler_yaml_prompt.go` still read these projections for analysis and for the legacy fallback. Migrating those consumers would change downstream behavior, and the linked issue keeps the public result and fallback unchanged for the first step.

2. **Keep the paired writes and centralize them in a helper that records both forms in one call.** Not evaluated in the PR or issue evidence. It would reduce call-site repetition but would keep two mutable sources of truth, so ordering drift between `promptImports` and the projections would remain possible.

## Consequences

**Positive**

- A single mutable source of truth for prompt contributions. Two accumulator fields and four paired-write sites are removed, and each new import handler records one entry.
- The public `ImportsResult` fields and prompt order are preserved. New parser tests cover mixed standard and agent imports, runtime and substituted entries, and empty Markdown, and the existing workflow interleaving and legacy-fallback tests are retained.

**Negative**

- `ImportPaths` and `MergedMarkdown` are now computed at result assembly. Code that reads these projections from the accumulator before `toImportsResult` runs will see nothing, and any change to the order of `promptImports` now changes both projections.
- The Markdown separator logic moved to `import_accumulator.go` and runs once at assembly. The test in `connector_documentation_test.go` now depends on `toImportsResult` rather than on accumulator fields.
