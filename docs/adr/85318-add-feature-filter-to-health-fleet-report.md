# ADR-85318: Add `--feature` Filter to Health Fleet Report

**Date:** 2026-12-07\
**Status:** Proposed (PR review is separate)\
**Deciders:** [@pelikhan](https://github.com/pelikhan) (PR author; requested feature filtering for fleet health reports)\
**Pull Request:** [#85318](https://github.com/github/gh-aw/pull/85318)

## Context

The fleet report from `gh aw health` covers active agentic workflows on the repository's default branch. Assessing only workflows that opt into a feature, such as `system-prompt: lazy`, required collecting and then manually filtering the full report. That does unnecessary run-inventory work for workflows outside the feature set.

Workflows are discovered from the default-branch registry, while their feature declarations are in their Markdown source frontmatter. The health report pins collection to the default branch's commit SHA; reading feature declarations from a different revision could make the filter inconsistent with the report. Collection can span checkpoint resumes, so the selected filter and each workflow's match result must also remain consistent across resumes. This decision matches declarations in each workflow's own frontmatter; it does not resolve imported files.

## Decision

Add a repeatable `--feature NAME[=VALUE]` flag to `gh aw health` fleet mode and a matching `features` argument to the MCP `health` tool. The flag is only valid when no workflow name is supplied.

For each registered workflow, read its Markdown source from the pinned default-branch tree, using a local Git blob when available and the GitHub blobs API otherwise. Match the `features` frontmatter map: `NAME` matches a present non-null value except boolean `false`, while `NAME=VALUE` matches the declared value exactly. All repeated filters must match.

Apply the filter before run inventory. Inventory only the retained workflows using their workflow IDs; exclude non-matching workflows from subsequent health verification. Report the normalized filters and number of excluded workflows in fleet JSON, and show the exclusion count in the text summary.

Persist the normalized filters and per-workflow match results in the checkpoint. On resume, an explicitly supplied filter must equal the saved filter; omitting `--feature` reuses the saved filter. Bound source reads to 1 MiB per workflow and 16 MiB total for one application of the filter; return an error if either limit is exceeded.

## Alternatives Considered

1. **Filter only while rendering the report.** This would leave run inventory and verification unchanged, so it would not reduce work for workflows outside the requested feature set.
2. **Read source only from the local checkout.** This avoids GitHub API calls, but the checkout may not contain the pinned default-branch commit or its blobs. The API fallback keeps the lookup tied to the report's revision in that case.
3. **Resolve imports before matching.** This would include declarations supplied by imported files, but requires following and interpreting each workflow's import graph. The requested behavior is limited to direct frontmatter declarations, keeping the lookup bounded to one source file per workflow.

## Consequences

**Positive**

- Run inventory and verification are limited to matching workflows, while the report exposes the filter and exclusion count.
- Checkpoints preserve the filter and match results, so a resume cannot silently change scope and does not reread each already-matched workflow source.
- CLI and MCP users can request the same filtering behavior.

**Negative**

- A feature supplied only through an import is not matched, so the filtered report may omit workflows that receive the feature indirectly.
- A checkpoint cannot resume with an explicitly different filter; omit `--feature` to retain its saved filter.
- When source blobs are unavailable locally, lookup requires GitHub API requests. Source-size limits can also stop collection with an error.
