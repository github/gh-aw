# ADR-91660: Fail closed with guided diagnostics for legacy Jira and Linear connector migration

**Status:** Draft
**Date:** 2026-12-22
**Deciders:** pelikhan (PR author)
**PR:** [#91660](https://github.com/github/gh-aw/pull/91660)
**Linked issue:** none
**Refines:** [ADR-81788](81788-migrate-legacy-connector-safe-outputs-via-fix-codemod.md) (Jira and Linear behavior only)

## Context

Upgrading workflows that use the legacy Jira and Linear safe outputs with `gh aw fix` (the v1.5.4 upgrade is the reported case) leaves them unable to compile, and the errors do not explain the fix.

- For Jira, the codemod wrote `site: ""` and `issue-types: []` placeholders. These compile into `null` errors at `endpoints.site` and in every trigger `resourceOrigins`.
- For Linear, `vars.LINEAR_TEAM_ID` stayed under `team-id`, which the compiler rejects as an unknown option.
- Removing the placeholders is not a fix. The connector would then fall back to its `example.atlassian.net` and `Task` specimen defaults, which silently change the write target and issue type.

[ADR-81788](81788-migrate-legacy-connector-safe-outputs-via-fix-codemod.md) added the `legacy-connector-imports` codemod. It keeps resource grants for review and never invents them. In the Jira case, however, it still wrote empty placeholders into the import, and it did not explain the remaining steps.

Forces:

- Unblock affected workflows quickly.
- Never widen write authority (teams, projects, issues, site) from a mechanical rewrite.
- Make each remaining blocker actionable.
- Keep reruns idempotent on partially migrated files.

Unknown from PR evidence: how many downstream workflows hit the new guided error, and whether any operator has already edited files written by v1.5.4.

## Decision

For Jira and Linear, `gh aw fix --write` plans every destination before it edits anything.

- It binds a destination only from an exact authored literal, or from a grant that already exists on the import:
  - **Jira:** `site` comes from a literal `JIRA_BASE_URL` that is an exact HTTPS origin. `projects`, `issue-types`, and `issues` must be granted by the operator, because legacy Jira enforced none of them. If `JIRA_USER_EMAIL` or `JIRA_API_TOKEN` is present, the operator binds `rest-writer-secret` to one secret that contains `base64(email:token)`.
  - **Linear:** lowercase UUID literals in `team-id`, `project-id`, or `target` become `teams`, `projects`, or `issues` grants. Creation without a project becomes `linear-create-issue-in-team`. A `title`-only or `body`-only update becomes the matching sparse updater. A `linear-token` secret moves to `writer-secret`. With no token, `writer-secret` is set to the legacy `LINEAR_API_KEY`.
- If any destination is unresolved, the codemod writes nothing. It returns one guided error that lists each grant to review, names the legacy source, and ends with a ready-to-edit `imports:` example.
- The codemod never reads `vars.*` or secrets, never substitutes specimen defaults, and never drops a destination constraint.
- Empty or null import inputs, including the v1.5.4 placeholders, are not bindings.
- The compiler names the replacement grant or operation for leftover Linear options. The Jira `site` input declares an origin pattern.
- Azure DevOps behavior is unchanged and is out of scope.

## Alternatives Considered

1. **Keep the v1.5.4 placeholders and rely on compiler errors.** Rejected: the errors do not name the fix, and the `null` errors hide the missing grant.
2. **Fill unresolved values from `vars.*` or connector specimen defaults.** Rejected: the codemod cannot read repository variables or secrets, and the specimen values (`example.atlassian.net`, `Task`) would silently change the write target or issue type.
3. **Apply the resolvable destinations and leave the rest for review.** Not chosen. The PR body does not discuss this option; it is inferred from the all-or-nothing design. A partial write leaves a file that still fails to compile and mixes migrated and unmigrated destinations.

## Consequences

Positive:

- Blocked runs make no edits. Each blocker names its grant and gives an example.
- Write scope is never widened silently. Only exact authored literals and existing reviewed grants become bindings.
- Reruns on partially migrated files produce the same guidance. Reviewed files compile; the PR tests this against real downstream workflow states.

Negative:

- Jira migrations need manual grants for `projects`, `issue-types`, and `issues` even when the legacy workflow worked without them. This is more manual work than the placeholder output.
- A site defined only as a repository variable needs manual binding.
- Migration logic grows by a new ~450-line codemod file. Azure DevOps still writes empty placeholders, so two migration behaviors coexist.
- Operators must bind the REST writer secret explicitly when separate Jira credentials exist.
