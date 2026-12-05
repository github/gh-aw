# ADR-84736: Add Experimental Issue Artifact Safe Output

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84736](https://github.com/github/gh-aw/pull/84736)

## Context

Workflows publish reports through `upload-artifact`, but those files attach to the workflow run and are not visible on the issue where the work is tracked. The existing `update-issue` path can set artifacts by name, but it edits the issue's artifact set. A workflow that only needs to add one report must not rewrite the issue body or existing artifacts. GitHub issue artifacts are in public preview, and the implementation writes through `POST /repos/{owner}/{repo}/issues/{issue_number}/artifacts` with API version `2026-03-10`.

Forces:

- Artifact content is produced by an agent, so it is untrusted and must pass threat detection before publication.
- Publishing must not edit the issue body or any existing artifact.
- The preview API may change, so the feature must be opt-in and labeled experimental.
- Each artifact is a separate POST, so a failed or unconfirmed request can leave the outcome unknown.
- Count, size, and type must be bounded at tool invocation and again at publication.

## Decision

Add an opt-in, experimental `safe-outputs.create-issue-artifact` safe output that attaches one new artifact to an existing issue per request.

- Each artifact supplies `name`, an optional `type` (`generic`, `plan`, `link`, or `embedded_html`; default `generic`), and exactly one of an inline `body` or a literal absolute `path`. The safe-outputs MCP backend reads `path` content before the request is recorded, within the workspace and `/tmp/gh-aw/agent` as described in the tool schema.
- Limits: `max` defaults to 1 and is capped at 5. `max-size` defaults to 1 MiB (`1mb`). `allowed-types` defaults to all supported types. The limits are enforced at invocation and at publication.
- Target: a fixed issue by default. With `target: '*'`, `issue_number` names the issue and may be a temporary ID from the same run in the same repository. Pull requests are rejected.
- Publication is gated on a `success` threat-detection verdict. Warning, failure, skipped, and missing verdicts do not publish. Staged mode does not write.
- Each artifact is created with a single POST and is not retried. An indeterminate outcome is reported as `operation_outcome: "indeterminate"`.
- The change is reflected in the tool schema, compiler validation, the safe-output handler registry, the reference docs, the specification, and the TLA+ publication model.

## Alternatives Considered

1. **Use `upload-artifact`.** Files attach to the workflow run and are not visible on the tracking issue. Rejected because issue visibility is the goal.
2. **Use `update-issue` artifacts.** It can set artifacts by name, but it edits the issue's existing artifact set. Rejected because the requirement is to add one artifact without editing the issue or existing artifacts.
3. **Post the content as an issue comment with `add_comment`.** Comments are visible, but they are not issue artifacts. They do not appear in the issue's artifact list and do not carry an artifact type. Rejected.
4. **Ship as a stable feature now.** Rejected because the underlying API is in public preview and its contract may change.

## Consequences

Positive:

- Reports appear on the tracked issue as artifacts without rewriting the issue body or existing artifacts.
- Threat detection gates publication, and count, size, and type limits are enforced at both invocation and publication.
- Opt-in and experimental labeling limits exposure while the preview API is in use.

Negative:

- The feature depends on a public-preview API at version `2026-03-10`. A contract change would require code changes.
- A failed or unconfirmed POST leaves the outcome unknown. There is no automatic retry, so an operator must check the issue manually.
- Up to five separate requests per run can leave a partial set of artifacts if a later request fails.
- Only a `success` verdict publishes, so a warning can block an artifact whose content is benign.
- The change spans Go compiler code, JavaScript handlers, tool schemas, the threat-detection path, and the TLA+ model, which raises maintenance cost.
