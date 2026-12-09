# ADR-86514: Explain GitHub Integrity Defaults and PR Revision Access

**Date**: 2026-12-09
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [PR #86514](https://github.com/github/gh-aw/pull/86514)

## Context

Strict compilation previously printed the GitHub guard-policy report only when a workflow set a guard field (`allowed-repos`, `min-integrity`, `blocked-users`, `trusted-users`, or `approval-labels`). Workflows that relied on the automatic defaults therefore got no report. For public repositories, that hid the automatic `min-integrity: approved` floor. Authors could see that a PR-triggered workflow read PR metadata but not the diff or changed files, and had no compile-time explanation.

The gateway evaluates `pull_request_read` metadata (`get`) separately from revision content (`get_diff`, `get_files`). An approved author or approval label can make metadata readable without promoting the diff or changed-file patches, which have `none` integrity. A higher floor can therefore admit metadata while denying revision content.

Forces:

- The automatic defaults are visibility-based (public: `approved` and `public`; private or internal: `none` and `all`), and the runtime resolves them. The compiler cannot know the effective visibility without a lookup.
- Policy defaults and enforcement must not change in this PR.
- Reviewers who must read untrusted patches need a documented, per-workflow way to opt in without weakening other workflows.

## Decision

Make the strict compile report describe GitHub guard-policy behavior whenever GitHub tools are enabled, and do so without repository-visibility lookups:

1. `buildGuardPolicyDryRunReport` no longer returns nil when no guard fields are set. It returns nil only when GitHub tools are disabled. Unset `min-integrity` and `allowed-repos` render as automatic runtime values for public, private or internal, and visibility-lookup-failure cases.
2. For PR-triggered workflows that expose `pull_request_read` and do not use lockdown or `min-integrity: none`, the report adds an advisory that metadata and revision content are checked separately. This uses a new `WorkflowData.PRTriggerExposesPullRequestRead()` helper, which shares tool-availability logic with prompt-tool validation.
3. The integrity reference documents the split. It corrects the `allowed-repos` default, adds a visibility-based defaults table, and shows a dedicated public-repository reviewer that explicitly sets `min-integrity: none`, uses the read-only token, disables checkout and shell access, and exposes only `pull_request_read`.

Runtime policy defaults and enforcement are unchanged.

## Alternatives Considered

1. **Look up repository visibility at compile time and print the resolved policy.** This would show concrete values instead of "automatic at runtime" ranges. Not chosen: the documentation says the report reports configured values and automatic defaults "without looking up repository visibility". The PR does not state its rationale, so the reason for avoiding the lookup is inferred. The gateway also overrides scope to `public` at runtime, which compile-time lookup could not capture.
2. **Keep the report gated on explicit guard fields and document the defaults only.** This is the smallest change. Not chosen: the PR states that the old gate hid the automatic `approved` floor, so authors who rely on defaults would still see no compile-time signal.
3. **Change the automatic floor for PR-triggered workflows, or raise the default floor so reviewers can read diffs.** Not chosen: the PR states that policy defaults are unchanged. Instead it documents an explicit per-workflow opt-in to `none` for dedicated reviewers.

## Consequences

Positive:

- Strict compilation of any GitHub-enabled workflow now shows the effective guard-policy defaults, including the automatic public `approved` floor.
- PR-triggered workflows get an advisory that metadata and revision content are gated separately, so a floor that admits metadata but denies diffs is explained at compile time.
- The integrity reference matches the code, including the corrected `allowed-repos` default and the visibility-based defaults table.

Negative:

- Strict output grows for every GitHub-enabled workflow, including those with no explicit guard configuration.
- The report cannot state the resolved values for the current repository. It shows ranges such as "public: approved; private/internal: none", and the advisory cannot confirm the runtime visibility or scope override.
- The documented reviewer pattern (`min-integrity: none` with PR read access) exposes untrusted PR patches to the agent for that workflow. Mitigations in the example are a read-only token, no checkout or shell access, and no write credentials or safe outputs. Other workflows keep their own policy.

*Drafted by the Design Decision Gate from PR #86514 evidence. Review and complete before merging.*
