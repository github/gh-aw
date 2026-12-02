# ADR-83115: Add a Review-First OpenVEX Safe Output

**Date:** 2026-12-02\
**Status:** Accepted\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83115](https://github.com/github/gh-aw/pull/83115)\
**Related Issue:** None referenced in the PR body

## Context

Workflows have no built-in way to propose structured [OpenVEX](https://openvex.dev/) statements for vulnerability response. The PR body states this gap and scopes the change to an OpenVEX-first, reviewable path that does not merge or publish statements automatically. CSAF output is explicitly out of scope.

The forces visible in the diff are:

- A VEX statement is a security assertion. Agent-generated evidence is not verification, so the output must be validated and reviewed before it takes effect.
- `not_affected` claims need a machine-readable justification and supporting evidence. `affected` claims need an action statement. The handler enforces both (`actions/setup/js/create_openvex.cjs`).
- Agents must not choose the target repository, base branch, branch name, or draft status. Those are set by the trusted handler (`create_openvex.test.cjs` covers the rejection of agent-supplied overrides).
- OpenVEX content can appear in logs, artifacts, and draft PRs, so embargoed details must not reach public repositories. Documentation warns against this; the handler also rejects selected disclosure markers and credential-like values, but this heuristic cannot guarantee detection of all sensitive content.
- The existing safe-output handlers (for example `create_pull_request` and `create_security_advisory`) set the precedent for trusted handlers that write through the GitHub API with scoped tokens.

## Decision

Add a `create-openvex` safe output. Each invocation creates one OpenVEX 0.2.0 statement as a new draft pull request against the workflow repository's default branch:

- The agent supplies `vulnerability`, `product` (a Package URL), `status`, and the status-dependent fields (`justification`, `impact_statement`, `action_statement`, `status_notes`).
- The trusted handler builds the document, validates it against OpenVEX 0.2.0 rules, writes it to `vex/<slug>-<timestamp>-<random>.json` on a new `gh-aw/openvex/...` branch, and opens a draft PR. The handler always sets `draft: true`.
- The handler never merges or publishes. A maintainer must verify the evidence and merge the PR.
- The default limit is `max: 1` per run. `max: -1` is an explicit unlimited configuration; expression-resolved values remain capped at 1 through 10. `staged: true` previews the validated document with no credentials or API calls.
- The handler requires `contents: write` and `pull-requests: write` in the trusted safe-output job. It is wired through the handler manager, manifest, tool schemas, compiler job handlers, and the workflow schema.

## Alternatives Considered

1. **Generic `create-pull-request` with agent-authored VEX JSON.** This reuses an existing output. It would not validate the OpenVEX structure, would not enforce the `not_affected` evidence rule or the `affected` action rule, and would leave the agent in control of the path and base. It was rejected because the security-assertion rules would depend on the agent following instructions.
2. **Direct commit or auto-merge of statements to the default branch.** This would publish security assertions without maintainer review. It was rejected because the PR body requires that statements not be merged or published automatically.
3. **CSAF output.** Noted in the PR body as out of scope for this change. Not evaluated further.

## Consequences

### Positive

- Every statement is schema-validated and reviewed in a draft PR before it is merged. `not_affected` without a justification and evidence is rejected before any API call.
- The agent cannot redirect output to another repository, branch, or non-draft PR. Those values are fixed by the trusted handler.
- Staged mode lets reviewers preview the exact document without writes.
- The output is registered consistently across the handler manager, manifest, action outputs (`created_pr_number` and `created_pr_url`), and tool schemas, with unit and compiler tests.

### Negative

- Statement content is visible in workflow logs, artifacts, and the draft PR. A heuristic gate rejects selected disclosure markers and credential-like values, but cannot detect every sensitive detail; embargoed vulnerability details cannot be safely handled in a public repository.
- Duplicated tool definitions (`actions/setup/js/safe_outputs_tools.json` and `pkg/workflow/js/safe_outputs_tools.json`) and the handler registration widen the surface that must stay in sync.
- On an ambiguous branch-creation failure, the handler can leave an orphan `gh-aw/openvex/...` branch. The error message warns about this, but no cleanup is automated.
- Not verified: live GitHub execution and independent OpenVEX conformance testing. The PR body reports that broader test runs hit sandbox and network failures, so the final full gate was not run.
