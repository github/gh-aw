# Hash and scan the authored workflow source instead of the mutable raw frontmatter

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88317](https://github.com/github/gh-aw/pull/88317)
- **Issue:** [#88312](https://github.com/github/gh-aw/issues/88312)
- **Related:** [ADR 88292: Read experiment settings only from the experiments feature slice](88292-read-experiments-settings-only-from-experiments-slice.md)

## Context

Issue #88312 identifies three whole-document consumers that still read the mutable `WorkflowData.RawFrontmatter` map during compilation:

- frontmatter and routing hash calculation (`pkg/workflow/compiler_yaml.go`),
- secrets-serialization expression scanning (`pkg/workflow/expression_secrets_serialization_validation.go`),
- authored shell-block evaluation scanning (`pkg/workflow/template_injection_validation.go`).

The compiler already captures an immutable authored source document (`WorkflowData.SourceDocument`, an `aw.Document`) before preprocessing, import merging, and defaults are applied. Hash inputs and security scans should reflect what the author wrote, not a mutable map that is shared with the rest of the compile.

Until this PR, the hash APIs also received `RawFrontmatter` to read the `inlined-imports` setting. The PR changes the field comment to "mutable compatibility map for remaining trigger readers", so the field is expected to be removed in a later change.

Constraints:

- Hash formats, diagnostics, import precedence, dry-run behavior, and scan rules must not change.
- Compiling the repository's workflows must produce no lock file changes.
- Programmatic callers may supply only YAML (`FrontmatterYAML`) without a source document, and the compiler already has a disk fallback when `RawMarkdown` is empty.

## Decision

1. **Hashing.** `generateYAML` takes frontmatter and body from `SourceDocument` (its frontmatter lines and trimmed Markdown) when the document has a frontmatter location. Otherwise it uses `FrontmatterYAML` and `RawMarkdown`. The frontmatter, routing, and body hash functions receive a small settings map, `{"inlined-imports": Slices.WorkflowPolicy.InlinedImports}`, instead of `RawFrontmatter`. The existing disk fallback is kept.
2. **Whole-document scans.** Add `WorkflowData.authoredFrontmatter()`. It returns `SourceDocument.Frontmatter` when a document is set. Otherwise it decodes `ResolvedFrontmatterYAML`, or `FrontmatterYAML` if that is empty, with go-yaml. It returns nil when neither is set. Secrets-serialization scanning and authored shell-block evaluation scanning call this helper instead of reading `RawFrontmatter`. Compiled Markdown, resolved custom, safe-output, and secret-masking steps, the effective `runs-on` value, and imported content are scanned as before.
3. **Caller contract.** `WorkflowData` documents that programmatic callers validating authored frontmatter should set `SourceDocument`, including for decoded-only input, or supply `FrontmatterYAML`.
4. **Tests.** `TestSourceDocumentHashes` compares frontmatter, body, and routing hashes across file, string, dry-run, parsed-text, and disk-fallback compiles. `TestSourceDocumentDiagnostics` checks that the secrets-serialization and CTR-006 diagnostics are identical across file, string, dry-run, and parsed-text compiles.

## Alternatives Considered

1. **Keep reading `RawFrontmatter`.** This is the smallest diff. It was rejected because the issue identifies the map as mutable state, so hashes and security scans would depend on the state of a shared map rather than on the authored document.
2. **Always re-read and re-parse the workflow file from disk.** This would use one path for every compile mode. It was rejected because string-based and programmatic compiles may have no file to read, so the parsed-content path must still exist. A file-only path would also add I/O and a second parse to every compile.
3. **Always decode `FrontmatterYAML` for scans, ignoring `SourceDocument`.** It was rejected because `FrontmatterYAML` is the resolved representation, not the authored text that the issue asks the scans to read. It remains only as the fallback when no document is available.

## Consequences

Positive:

- Hashes and whole-document security scans read the authored document captured before preprocessing and imports, so they do not depend on the mutable raw map.
- The new tests show identical hashes and diagnostics across file, string, dry-run, parsed-text, and disk-fallback compiles.
- The hash APIs receive only the resolved `inlined-imports` setting, so `RawFrontmatter` is no longer an input to them.

Negative:

- Programmatic callers now have two inputs, `SourceDocument` and `FrontmatterYAML`. If neither is set, `authoredFrontmatter()` returns nil and the scans silently find nothing in the frontmatter.
- The YAML fallback adds a decode step and a new error path, `decoding authored frontmatter for validation`.
- `RawFrontmatter` still exists for trigger readers, so the mutable map remains until the follow-up change.
