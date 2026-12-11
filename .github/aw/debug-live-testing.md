---
description: Prepare reviewed branches and run explicitly authorized, bounded live debugging tests.
disable-model-invocation: true
---

# Live Workflow Testing

Load this guide only for permitted live testing, not ordinary diagnosis,
compile-only checks or existing-run health. First follow the
[shared strategy](debug-agentic-workflow.md) for requested scope, host
restrictions and review requirements. This procedure grants no authorization.

## Run an Unmodified Default-Branch Workflow

If the user explicitly requests an existing workflow from the repository's
default branch, **dry-run is not required** if the workflow is unmodified.
Do not recompile, replace its published lock with a diagnostic lock, or require
a feature branch solely to dispatch it.

Resolve the repository's actual default branch; record its current commit.
Review the published source, generated lock, imports and pins at that commit;
apply the authorization, effect-scope, run/time/spend bounds, monitoring and
stop conditions in [Live Debug Loop](#live-debug-loop). Dispatch with
`gh aw run WORKFLOW --ref DEFAULT_BRANCH`, rechecking the remote commit before
dispatch and verifying the resulting run SHA.

This exception does not override stricter host or repository restrictions,
including Copilot cloud's dry-run-only dispatch rule. Any workflow change
returns to the branch preparation and review gates below; authorization for an
unmodified default-branch run does not cover a changed revision.

## Test Workflow Changes from a Branch

Before live-test authorization, tell the user: live testing workflow changes
requires a published feature branch containing the reviewed Markdown and
generated lock. Name the branch and exact commit; reuse the current suitable
branch. Draft PR recommended, not required; merge not required. If publication
is pending, state that the agent will prepare and publish the branch before dispatch.

Unpublished workflow files: recommend a feature branch and draft PR; do not
require a merge to the default branch or end with a generic refusal. Reuse an
existing suitable branch or PR. Agent prepares the patch, compiles and reviews
source and generated lock, then publishes them together when authorized. The PR
is for review; creating it is not live execution approval.

After the live gates below pass, dispatch the exact reviewed branch
with `gh aw run WORKFLOW --ref REVIEWED_BRANCH`. Verify its remote commit before
dispatch and the resulting run SHA after. Review imports, runtime/action
pins and immutable worker profiles; selecting a branch does not update
dependencies or worker revisions pinned elsewhere.

A branch is not an isolated test environment: repository secrets, queue
branches, memory, issues, PRs and other outputs can still be shared with
production. Keep the approved effect scope and required protections; use a
reviewed dry-run lock to test startup without compiler-managed mutations.
If compilation reports an unverified engine release age, verify the pinned
release's publication time against every applicable `engine.cooldown` before
dispatch. A passing compile gate does not attest to release age.
Dry-run suppresses queue writes and worker launches, so it cannot verify live
dispatch. Under the [work-queue protocol](work-queue.md), the first trusted
producer submit creates the queue branch with its Work; do not demand
administrator seeding or repository-rule inventories for queue use.

If another gate blocks execution, state the specific blocker and the smallest
authorized resolution. Branch/PR preparation is progress but does not override
no-dispatch contexts, credential denials, missing required protections or
unresolved review findings. Never switch refs, credentials or execution
contexts to evade a failed gate.

## Live Debug Loop

Put the dispatch ref and exact reviewed commit in the user-visible
authorization packet. Workflow changes: publish the reviewed test branch
first; a PR alone does not fix which revision runs. Unmodified
default-branch runs use the published revision above without a test branch.
Branch publication does not substitute for live-effect authorization.

For a modified-workflow branch dispatch, require a completed
[branch-dispatch security gate](debug-security-review.md) for current source/lock hashes:
triggers/imports/pins, permissions/OIDC, declared credential
sources and flows, destinations, external writes and changed approval
protections. This gate is not required for authoring, editing, compilation,
local reproduction or an unmodified default-branch dispatch. Every live
dispatch needs valid human authorization: the agent gathers and reviews
evidence; the human validates the agent-prepared packet and authorizes
effects. Specify run-count, time/spend caps, monitoring deadline/poll interval;
default to one run.
For modified-workflow branch dispatches, explicit
[session authorization](debug-security-review.md#session-authorization) may
cover later agent-reviewed iterations within its recorded scope and bounds.
Any compiler security warning revokes it; a later clean compile does not
reinstate it. This authorization does not cover other dispatches.
Record host/repo, workflow, inputs, reviewed commit and remote ref. Recheck the
ref before `gh aw run WORKFLOW --ref REVIEWED_REF`; verify the resulting run SHA.

| Outcome | Required action |
| --- | --- |
| Dispatch 403 or audit/log collection denied | Stop live iteration; preserve redacted denial/patch; diagnose/patch. |
| Audit nonzero exit, run pending/in progress | Confirm same-run status; poll within approved bounds. Deadline expiry leaves verification incomplete. |
| Other audit/log collection error | Evidence unavailable; diagnose/patch, not another run. |
| Dispatch timeout/no run ID | May have started. Reconcile by approved identity/time; no match remains unknown. Stop without redispatch. |
| Moved ref or mismatched SHA | Invalidate review/test claims; keep actual identity/evidence as unverified; stop. |

No automatic dispatch retries or credential/API/session swaps, push-trigger or
manual-dispatch workarounds. Stopping iteration does not cancel started runs;
cancel only when authorized. Audit matching completed runs, add regressions,
and revalidate every revision before another approved iteration.
