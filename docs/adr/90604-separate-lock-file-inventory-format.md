# ADR-90604: Separate the lock-file inventory format from workflow compilation

**Date**: 2026-12-19
**Status**: Draft
**PR**: #90604
**Related issue**: #90595

## Context

Compiled workflows (`*.lock.yml`) embed a `gh-aw-manifest` comment in their header. It is a version 1 JSON inventory of the secrets, GitHub Actions, container images, MCP servers, webhook subscriptions, connector configs, and Markdown metadata references the workflow uses.

Before this PR, the inventory type, JSON encoding, normalization, and header extraction lived in `pkg/workflow` (`safe_update_manifest.go`, `mcp_manifest.go`, `compiler_markdown_metadata_references.go`), next to the compiler. Code outside the compiler had to import the whole `pkg/workflow` package to read the inventory. Examples in the diff are audit BOM evidence (`pkg/cli/audit_bom_evidence.go`), container image scanning (`pkg/cli/grype.go`), prior-manifest caching (`pkg/cli/mcp_safe_update_cache.go`), and grant (`pkg/cli/grant.go`).

Issue #90595 asks for one package that reads, normalizes, and writes the inventory, so audit and update tools can use the same format without going through the compiler. Its constraints are:

- The same inputs produce identical header bytes, including metadata references and escaped expressions.
- Reading a header preserves large numeric values and rejects malformed or extra JSON, as before.
- Older locks with no inventory still skip baseline comparison.
- An explicitly empty baseline still flags new secrets and unapproved actions.
- The format version stays at 1.

## Decision

Move the inventory format and its readers into a new package, `pkg/workflow/lockmanifest`:

- `lockmanifest/manifest.go` defines `Manifest`, its record types (`Action`, `Container`, `ResolutionFailure`, `MemoryValidationScript`, `MCPServer`, and others), `Version = 1`, `Extract` for reading a lock header, and header encoding.
- `lockmanifest/metadata.go` holds the Markdown metadata reference records.
- The compiler still collects the inventory and assembles the document. It passes the existing metadata header and Markdown records to `Manifest.Header` before writing the header, even when header output is disabled.
- Safe update still chooses the baseline and applies approval policy. The new package does not own either.
- Callers in `pkg/cli` and `pkg/workflow` import `lockmanifest` directly.

Out of scope, per issue #90595: moving inventory collection, file access, approval policy, full-workflow validation, and any change to the format version.

## Alternatives Considered

1. **Keep the format in `pkg/workflow` and export helpers.** This avoids import churn. However, audit, container analysis, and cache code would still depend on the compiler package, and format tests would still need the compiler. Rejected because the issue requires format tests to run without the compiler.
2. **Move collection, approval policy, and validation together with the format.** This would give one "safe update" package. Rejected because the issue lists these as non-goals. It would also move file access and policy into the format package and widen the change.

## Consequences

**Positive**

- Audit, container analysis, prior-manifest caching, grant, and workflow security checks can read the inventory without importing the compiler, and format tests run without it.
- One normalization and encoding path produces identical header bytes for identical inputs.
- Contributor docs (`CONTRIBUTING.md`, `pkg/workflow/README.md`, and the lock-file header and safe-update specs) point to the new package.

**Negative**

- The PR touches 66 files, many of them import and type-name updates (`workflow.GHAWManifest*` to `lockmanifest.*`). This raises review load and the risk of a missed call site.
- The header format is now read in two places that must stay in step: the Go `lockmanifest` package and the JavaScript reader `actions/setup/js/lock_file_headers.cjs`, which the header spec lists as a reader. Whether this PR changes the JavaScript reader is not verified from the reviewed evidence.
- Policy belongs in the callers, not in the format package. Contributors must keep that boundary when they add fields.

## Change Log

- 2026-12-19: Draft created from PR #90604 evidence (title, body, linked issue #90595, changed files, and the new `lockmanifest` package).
