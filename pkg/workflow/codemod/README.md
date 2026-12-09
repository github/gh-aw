# codemod Package

> Source-preserving transformations of authored agentic workflow frontmatter.

## Overview

`codemod` edits the authored AST from [`aw`](../aw/README.md), not compiler-generated defaults. Its operations preserve Markdown and merge frontmatter edits into the original YAML so comments, quoting, and unrelated source formatting remain intact.

## Dependencies

Internal dependencies are `pkg/workflow/actions` and `pkg/workflow/aw`.

## Public API

| Symbol | Description |
|--------|-------------|
| `Frontmatter` | An editing view containing the parsed `aw.Document` and its source text. |
| `Apply` | Runs a transformation atomically. On error, it returns the original content; a no-op returns byte-identical content. |
| `Frontmatter.Lookup` | Looks up an exact mapping path and distinguishes an absent field from a present `null`. |
| `Frontmatter.Edit` | Applies semantic edits to an independent document and preserves the Markdown body. |
| `Frontmatter.Set`, `Remove`, `Rename`, `PruneEmpty` | Updates authored mapping paths while retaining source syntax when possible. |
| `Frontmatter.Comment` | Adds a single-line annotation to a mapping field without replacing existing comments. |
| `Frontmatter.TransferInlineComment` | Preserves inline comments from a source mapping path's key and value by appending them to a destination mapping field under a sequence. The source path contains keys; the destination path contains keys and sequence indexes. It returns nil when the source has no inline comment, and errors for empty paths, missing entries, invalid destination paths, or source-syntax failures. |
| `Frontmatter.RewriteText` | Applies a lexical transformation to frontmatter while keeping the Markdown body outside the edit. |

When `Rename` finds that the destination already exists, that destination remains authoritative. Edits that fail validation leave the original content unchanged.

`Frontmatter.MergeSequence` merges sequence values at a mapping path, while
`Frontmatter.Move` moves a value between mapping paths. Both operations preserve
unaffected source formatting.
