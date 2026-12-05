# ADR-84476: Bind Signed Draft PRs to the Exact Tested Git Tree and Parent

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR author: pelikhan)\
**Pull Request:** [#84476](https://github.com/github/gh-aw/pull/84476)

## Context

`create-pull-request` publishes an agent-produced patch or bundle. A passing test of that patch does not show that publication used the same bundle, the same parent, or the same tree. Publication can select a different bundle when both bundle and patch are present, rebase onto a newer base, or fall back to another transport. The linked issue (#83954) records this gap and asks for an opt-in contract in which the published tree and parent equal the trusted tested candidate, and signing may change only the commit SHA.

Constraints from the PR evidence:

- Existing workflows must keep their current behavior unless they opt in.
- Draft PRs and signed commits must remain supported.
- The test must run outside the publishing trust domain: read-only candidate files, no network, no runner credentials, no `.git` directory, and no Actions outputs.
- GitHub opens a PR by branch name, not by commit SHA. A later write to the head branch could change what the PR shows.

The PR does not report measured runtime or cost for the extra test job.

## Decision

Add an opt-in `safe-outputs.create-pull-request.tested-candidate` mode with three parts.

1. **Independent test job.** The compiler generates a `tested_candidate` job. It downloads the single agent transport, checks out the trusted base commit, and runs the configured command in a digest-pinned container with no network. A trusted supervisor records pass or fail, bound to the candidate, transport digests, test policy, run, and attempt. The test's stdout is not evidence.
2. **Candidate binding.** The publisher recomputes the same evidence from the same bundle, companion patch, parent, and tree. Any mismatch blocks publication. The mode accepts one same-repository proposal based directly on the triggering branch commit, on `push` or `workflow_dispatch` only. Symbolic links and submodules are rejected.
3. **Create-only signed publication.** The publisher creates blobs, a tree whose base is the tested parent, and a commit through the REST API. It requires GitHub to return a verified signature whose tree and single parent match the evidence. It then creates a new head ref and opens a draft PR. It never updates an existing ref, rebases, or falls back to another transport. If the base has moved, it stops. Before publication, a separate read step confirms that active rulesets block update and deletion of the head with no bypass actors.

## Alternatives Considered

- **Keep the existing bundle or patch transport and compare hashes before publishing.** This needs the least new code. It was rejected because a pre-publication hash check does not bind publication to a tested tree and parent when publication can still select another bundle, rebase, or fall back.
- **Run the test in the publishing job after unsetting selected environment variables.** This avoids a separate job. It was rejected because unsetting variables does not establish credential-free isolation, and the publishing job holds write credentials and workspace state.
- **Keep the legacy signed-push helper and add a fixed-base check.** The helper already has `requireBaseRefMatch`. It was rejected as insufficient on its own because the helper can still rebase onto another parent and is not a complete new-branch and tested-tree policy.

## Consequences

Positive:

- The published tree and single parent equal the tested candidate. Any candidate change requires a new test run.
- Workflows that do not opt in keep the existing behavior.
- The publisher fails closed on missing evidence, ambiguous artifacts, unsupported shapes, base drift, or an unprotected head.

Negative:

- The mode needs a matching compiler and pinned actions release. An older signing-capable release is not enough.
- Authors must configure active branch rulesets for `gh-aw-tested-*` (or the preserved head name). If the workflow token cannot see bypass actors, the author must add a `GH_AW_TESTED_RULES_READER` secret.
- The author must pin and maintain a test image that contains all offline dependencies. The added job's runtime and cost are unmeasured.
- If PR creation fails after the ref is created, a verified branch may remain. The publisher does not repair or reuse it.
- The first version supports one PR, one same-repository candidate commit, and the `push` and `workflow_dispatch` triggers only. Other shapes need a separate design.
