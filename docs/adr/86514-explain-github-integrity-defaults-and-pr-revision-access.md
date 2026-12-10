# ADR-86514: Explain GitHub Integrity Defaults and PR Revision Access

**Date**: 2026-12-09
**Status**: Proposed
**Deciders**: pelikhan (PR author)
**Related**: [PR #86514](https://github.com/github/gh-aw/pull/86514)

## Context

Strict compilation previously printed the GitHub guard-policy report only when a workflow set a guard field (`allowed-repos`, `min-integrity`, `blocked-users`, `trusted-users`, or `approval-labels`). That hid the automatic `min-integrity: approved` floor from authors of public-repository workflows that relied on defaults. A PR-triggered workflow could read PR metadata but not the diff or changed files, with no compile-time explanation.

The gateway evaluates `pull_request_read` metadata (`get`) separately from revision content (`get_diff`, `get_files`). An approved author or approval label can make metadata readable without promoting the diff or changed-file patches, which have `none` integrity. The [gateway v0.5.18 regression test](https://github.com/github/gh-aw-mcpg/blob/v0.5.18/internal/proxy/pr_content_guard_test.go) demonstrates the split: approved metadata passes at `approved`, but the patch content passes only at `none` in the tested cases.

Repository visibility is resolved on the runner. Offline compilation must not require GitHub API access, and a workflow that needs to read untrusted patches must opt in deliberately without weakening other workflows.

## Decision

Report GitHub guard-policy behavior in `gh aw compile --strict` whenever GitHub tools are enabled. Explain the configured policy and automatic cases rather than looking up visibility, so authors can understand the defaults offline without mistaking the report for a runtime access check:

1. Show configured values and distinguish them from automatic defaults. With no guard policy configured, the runtime defaults are `approved` and `public` for public repositories or a failed visibility lookup, and `none` and `all` for private or internal repositories. The runner still resolves visibility and the gateway still enforces runtime restrictions.
2. For PR-triggered workflows that expose `pull_request_read` to the primary agent and do not use lockdown or an explicit `min-integrity: none`, explain that metadata and revision content are checked separately. Reuse prompt-tool validation's tool-availability logic to scope the advisory.
3. Update the [integrity reference](../src/content/docs/reference/integrity.md#reviewing-pull-request-content) to document the defaults, the split, and the explicit `min-integrity: none` opt-in for a dedicated public-repository reviewer with a read-only token, no checkout or shell access, and GitHub MCP tools limited to `pull_request_read`.

Runtime policy defaults and enforcement are unchanged.

## Alternatives Considered

1. **Look up repository visibility at compile time.** This could show concrete values for the repository at compile time, but would make the diagnostic depend on GitHub API access. It would not guarantee what the runner resolves or what the gateway enforces later.
2. **Document the defaults without changing strict output.** This would avoid additional compile output, but workflows that rely on defaults would still get no compile-time signal about the automatic `approved` floor or the difference between metadata and revision access.
3. **Lower the automatic floor for PR-triggered workflows.** A default of `none` would admit untrusted revision content without opt-in and would lower the floor for other exposed reads, not just diff access. Retain the default and require an explicit per-workflow choice.

## Consequences

Positive:

- Strict compilation makes the automatic public `approved` floor visible even when a workflow has no explicit guard configuration.
- The advisory explains why eligible PR workflows may read metadata without patches and points authors to a narrowly scoped opt-in.

Negative:

- Strict output grows for every GitHub-enabled workflow, including those with no explicit guard configuration.
- The report describes possible runtime defaults, not the resolved policy for the current repository or the outcome of any individual read.
- The documented reviewer deliberately exposes untrusted patches to the agent. The example limits GitHub access and omits write credentials and safe outputs, but the reviewer must still treat patches as untrusted data. Other workflows keep their own policy.
