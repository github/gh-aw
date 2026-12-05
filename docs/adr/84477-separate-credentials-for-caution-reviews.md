# ADR-84477: Use Separate Credentials for Caution Review Publication

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84477](https://github.com/github/gh-aw/pull/84477)

## Context

When `create-pull-request` changes protected files under `protected-files: request-review`, or when threat detection returns a caution, the handler publishes a `REQUEST_CHANGES` review. Before this PR, that review used the same GitHub client as PR creation, which carries the PR author's identity. GitHub rejects a review on one's own pull request, so the review fails and only the PR-body caution remains.

Issue #83793 asks for a supported way to obtain an independent blocking review without exposing reviewer credentials to the agent. The PR body states `Fixes #83793`.

Earlier, a `COMMENT` fallback was removed in #75335 because a comment is not an equivalent security gate. Caution PRs already withhold gh-aw auto-merge. Repository review rules remain necessary to enforce manual merge requirements.

Forces:

- The blocking review must come from an identity distinct from the PR author.
- Reviewer credentials must stay in the trusted safe-output job and out of agent configuration.
- A review-only failure must not block PR creation or unrelated safe outputs.

## Decision

Add an optional `safe-outputs.create-pull-request.review` block that supplies exactly one reviewer credential, either `github-token` or `github-app` (`client-id` and `private-key`). Use it only for the automated caution `REQUEST_CHANGES` review.

- When `review` is set, the handler publishes the caution review with a client built from the review token. When `review` is omitted, the existing PR author client remains the default.
- `review` is stripped from the agent-facing configuration, so credentials never reach the agent.
- For `github-app`, a preparation step mints a token requesting only `pull-requests: write`, scoped to target repository names. The step is `continue-on-error`, and the token is revoked after the job.
- Validation requires exactly one credential, allows only `pull-requests: write` for the App, rejects `repositories: ["*"]`, and requires explicit repository names for dynamic `target-repo` values.
- If review credentials are unavailable or review publication fails, the handler logs a warning and the PR remains created. It never falls back to a `COMMENT` review or to author credentials. Auto-merge stays withheld for caution PRs even when the review succeeds.

## Alternatives Considered

1. **Keep the single author client (status quo).** The review is rejected as a self-review, so the caution remains a PR-body notice with no blocking review. Rejected because it does not provide an independent gate.
2. **Restore a `COMMENT` review fallback when `REQUEST_CHANGES` fails.** A comment always succeeds under the author identity but does not block merge. #75335 removed this for that reason. Rejected.
3. **Rely only on `reviewers` or `team-reviewers`.** These options request human or bot reviewers but do not post a blocking review decision. The docs keep them separate from this feature. Rejected as a replacement, though they remain available alongside it.

## Consequences

Positive:

- Caution PRs can receive a real `REQUEST_CHANGES` review from an identity distinct from the author when `review` is configured.
- Reviewer credentials stay in the trusted safe-output job. App tokens are narrowly scoped and revoked after the job.
- Review-only failures do not block PR creation or unrelated safe outputs.

Negative:

- Operators must provision and rotate a second PAT or GitHub App with `pull-requests: write` on the target repository. Without `review`, behavior is unchanged.
- A failed or skipped review still leaves the PR created with only a warning, so enforcement depends on repository review rules that this change does not configure.
- The compiler, schema, and handler gain new branches (token steps, validation, config stripping), which increases maintenance surface.
