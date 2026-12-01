# Privileged Workflow Review and Recovery Runbook

Use this runbook to triage suspected risk in write-capable workflows without
expanding permissions or treating scanner leads as confirmed vulnerabilities.
Keep the repository open. This runbook documents a controlled exercise; it is
not evidence that a drill has occurred and does not authorize dispatch.

## Assign reviewers

Record a named accountable maintainer, an acknowledged backup, and an
independent human Security reviewer before closing the review. The
`uk-ai-operational-resilience` workflow names @dsyme as its audit-maintainer
contact. Select the backup from the repository maintainers and confirm their
acceptance; do not infer ownership from `CODEOWNERS`. Request a named reviewer
through the private coordinated-disclosure channel in [SECURITY.md](../../../SECURITY.md).
The Security reviewer must not be the change author or solely responsible
maintainer. If a role is unfilled, escalate and leave the review open.

## Inventory enabled privileged workflows

Capture the repository and commit SHA, then use the GitHub Actions workflow
inventory to identify workflows whose state is `active`. Compare that list with
the checked-in source and generated lock, or an explicitly recorded dynamic
workflow registration, at the captured SHA. Treat an unmatched path or
unavailable registration details as unknown and escalate; do not assume the
workflow is disabled. `active` status alone does not establish that a workflow
ran or that a permission is reachable.

For each in-scope workflow, record its Actions ID and state, source and lock
paths, triggers, workflow- and job-level token permissions, write-capable
safe outputs, credential sources, and the approval or human-review boundary.
Trace imported components and reusable workflows. Distinguish agent
permissions from downstream privileged jobs and describe the actual
authorization path. Mark missing or inaccessible evidence as unknown.

Keep alert identifiers, affected locations, reproduction details, and
dispositions in the restricted Security case. Public issues or discussions may
track only sanitized ownership, timing, and remediation status. Never include
secret values, raw scanner output, or private lead details in public reports.
If scanner access is unavailable, record that limitation privately; do not
interpret missing data or an empty response as a clean scan.

## Contain and rehearse recovery

If a concern is confirmed in an enabled path, target containment within 72
hours. Restrict only the affected workflow or trigger, or switch it to manual
review; preserve security scanning, branch protections, and unrelated
automation. Require a second reviewer before any privilege expansion. Escalate
promptly if reachability is confirmed, ownership is unclear, or no compatible
known-good recovery is available.

Exercise the fallback only in an explicitly non-production workflow using
dummy data and no production credentials, secrets, or external write targets.
Use a reviewed feature-branch revision or an isolated fixture. Record the
exact source and lock hashes, scope, authorization, stop conditions, and
monitoring bounds before any live dispatch. Follow
[debug-agentic-workflow.md](../debug-agentic-workflow.md) and its live-testing
gates. Do not dispatch production workflows or treat compilation as an
exercise.

The rehearsal must demonstrate that the scoped disable/manual-review path
blocks the intended automation, leaves security controls enabled, and can
recover to a compatible, reviewed known-good revision. Measure containment
from the exercise start to verified control of the affected path. A named
human reviewer must sign off on the evidence before automation is restored.
If any check fails, keep the affected automation disabled or under manual
review and escalate; do not broaden permissions to make recovery pass.

## Record the outcome

Keep the following record with the restricted incident evidence:

| Field | Required evidence |
|---|---|
| Ownership | Accountable maintainer, acknowledged backup, independent Security reviewer |
| Scope | Repository, commit SHA, workflow ID/path, source and lock hashes, affected trigger |
| Containment | Fallback used, start and verified-containment UTC times, measured duration |
| Controls | Security controls checked and evidence they remained enabled |
| Recovery | Known-good source/lock revision, compatibility checks, rehearsal result |
| Approval | Human sign-off identity and time before restoration, or reason restoration is blocked |
| Follow-up | Sanitized status, owner, due date, and private case reference |

Do not state that containment, recovery, or rehearsal succeeded without
recorded evidence. Keep the audit open until role assignments, private lead
disposition, required review, and human restoration sign-off are complete.
