# Separate GitHub command analysis from workflow policy

- **Status:** Draft
- **Deciders:** rabeckett (PR author), pending review
- **Date:** 2026-12-21
- **PR:** [#90964](https://github.com/github/gh-aw/pull/90964)
- **Issue:** [#90958](https://github.com/github/gh-aw/issues/90958)
- **Related:** [ADR 32849: Infer gh CLI permissions from step scripts](32849-infer-gh-cli-permissions-from-step-scripts.md)

## Context

Several workflow features need to understand the same GitHub CLI and API operations in shell scripts, but they make different decisions about them:

- **Job permissions** in the compiler suggest minimum read scopes and reject write commands in the activation and agent jobs (ADR 32849).
- **GitHub App token fixes** may grant permissions automatically only when every operation in the script is a known read-only use.
- **Post-step validation** must detect direct issue creation so that post-steps can list issues but cannot create them. Safe outputs remain the only write path.

Before this PR, the command catalog and recognition logic lived in `pkg/workflow` (`gh_cli_permissions.go`, with the JSON under `pkg/workflow/data/`). Post-step validation kept its own issue-creation detection in `post_steps_validation.go`. Command analysis therefore depended on the workflow compiler, and the same token could be judged differently by different callers.

Forces:

- The same fact (for example, `gh pr view 123` suggests read access to pull requests) must yield different decisions. If the same token also runs an unknown command, the App token fix must still require manual review.
- Command analysis should work without compiling a workflow, so it can be tested directly.
- Existing generated workflows, messages and suggested edits should not change. Issue #90958 requires this, but this draft does not independently establish it.

## Decision

Add a `pkg/workflow/ghaccess` package that owns recognition of GitHub operations in supplied scripts:

- It owns the embedded command catalog, `pkg/workflow/ghaccess/gh_cli_permissions.json`. The catalog moves from `pkg/workflow/data/` and is the single source of truth for subcommand and API path permissions.
- It exposes analysis results, not policy:
  - `SuggestReads` returns suggested read scopes for job permissions.
  - `WriteCommands` returns write operations that callers must handle.
  - `KnownReads` returns scopes only when every operation in the scripts is a known read-only use. The App token fix uses it.
  - `CreatesIssue` reports direct issue creation through `gh`, `gh api`, `curl`, or Octokit. Post-step validation uses it.
- Callers keep their own policy:
  - The compiler selects the scripts for each job, merges suggested reads without overriding explicit permissions, and reports writes as errors.
  - The App token fix declines to infer when operations are unknown.
  - Post-step validation still rejects direct issue creation.

The compiler no longer hardcodes permission tables or syntax checks for these callers. ADR 32849 is updated to point to the single catalog. This ADR records the boundary between analysis and policy.

## Alternatives Considered

- **Keep recognition in `pkg/workflow` and have post-step validation call into the compiler package.** Rejected: command analysis would still require the workflow compiler, which issue #90958 asks to remove.
- **Duplicate the command tables and syntax checks in each caller.** Rejected: the callers could drift. For example, `gh pr view` could count as a read in one place and as unknown in another.
- **Put caller policy in the shared package, such as "writes are errors" or "unknown means manual review."** Rejected: the App token fix and post-step validation apply different rules to the same facts, so a shared policy would couple them.

## Consequences

**Positive**

- There is one command catalog and one recognizer. Adding a subcommand group is a JSON change, and the subcommand pattern is built from the group keys (as in ADR 32849).
- Command analysis can be tested without compiling a workflow. The PR adds `ghaccess` tests for the moved logic and for issue-creation detection.
- Post-step issue-creation detection covers `gh issue create`, `gh api` calls to issue endpoints, `curl`, and Octokit calls in one place.

**Negative**

- The boundary must be maintained. A caller that inspects command syntax directly would bypass the catalog and recreate the drift this decision prevents.
- Recognition is still regex-based and heuristic. Unrecognized forms depend on callers failing closed, which is why `KnownReads` and `WriteCommands` exist.
- The PR moves about 590 lines of catalog and recognition code. It also edits ADR 32849 to point to the new location, which adds review and churn cost.

**Verification status**

- Equivalence of compiled output, messages and suggested edits is an acceptance criterion in issue #90958. This draft does not establish it. Reviewers should confirm it with the PR's test results before merging.
