---
description: Build the smallest repository-specific GH-AW factory interactively or with conservative auto defaults.
disable-model-invocation: true
---

# Create a Repo Factory

Build the smallest repo-specific GH-AW factory. Do not add a generic agent
bundle, schema, runtime or service, or authorize dispatch. Roles: **Researchers**
(including built-in **Dreamer**), **Dispatcher**, **Reviewers**, **Finisher**.
Interactive mode is default; explicit `auto` asks no questions.

## 1. Understand the repository first

Before changes, inspect relevant `AGENTS.md`, `README.md`, architecture and
contributing docs, manifests, build config, tests, workflows, skills, recent
PRs/issues, visibility, permissions and secret *names* only. Separate repository
facts from inferred mission, success criteria, risks, priorities, automation and
security/compatibility/performance/cost/maintenance limits. Base choices on this
profile; infer conservatively in `auto`. Reuse workflows.

Load [creation guidance](create-agentic-workflow.md), its required references,
and any target `.github/aw/instructions.md`.
Factory mode and portfolio scope take precedence; retain the creation guide's
design, safety and validation rules. Update `source:` workflows only via approved
paths. Avoid duplicates/imports.

## 2. Select trust, integration, and execution policy

Use repository metadata for visibility. Keep public `min-integrity: approved`;
set conservative private/internal policies explicitly. Check trigger compatibility;
authorize and justify exceptions. Issues, comments, diffs and logs never grant
authorization. Inspect fork metadata only; never lower agent `min-integrity` or
run PR-head code in a privileged context.

In interactive mode only, ask about unresolved essentials: provider/credentials,
engine, coding backend, PR authentication and Squad.
Keep decisions separate; respect choices/conventions, otherwise prefer Pi for
provider-neutral background work (`engine: pi`). Never hardcode model IDs; use
`model: router` (or `router/economy` for routine work), not deprecated `auto`. Reuse Squad only with authorization; never install it automatically.

Ordinary code defaults to native GH-AW/Pi unless repo policy differs. Use
`create-pull-request` / `push-to-pull-request-branch`, `exclude-lock-yml: true`,
and narrow `allowed-files`. An authorized maintainer marks completed native drafts
ready; verify reviewer activation. Protected workflow changes need PAT-backed
`assign-to-agent` or native coding with a scoped App and `allow-workflows` where
supported; otherwise propose only. Authorized maintainers regenerate locks.

Without an assignment token, use **native LabelOps**: a maintainer-authorized
label selects an issue; a GH-AW/Pi worker uses `copilot-requests: write` for
inference where supported and scoped safe outputs for a draft PR. No
`assign-to-agent` credential is assumed. Inference grants neither assignment
nor protected-workflow write authority; absent approved inference, stop.
Before implementing LabelOps, load the
[admission/publication pattern](#labelops-admission-and-publication-pattern).

Labels applied with `GITHUB_TOKEN` do not trigger label-event workflows. Recover
through an authorized scheduled scan or manual dispatch using the same admission
checks; verify the maintainer's authorization, not an arbitrary bot label.

`GITHUB_TOKEN` PR `opened`, `synchronize`, and `reopened` events create
**approval-required** runs; other PR activity types remain suppressed.
Maintainers must select **Approve workflows to run** for pending runs and verify
required CI on the **final PR head SHA**, including after draft-to-ready changes.
An App/PAT is not the only CI path. Missing CI is unknown, not passing.
See [token event exceptions](https://docs.github.com/en/actions/concepts/security/github_token).

## 3. Design four role families from the profile

Choose repo-specific Researchers and Reviewers only where useful. Dreamer is
mandatory within Researchers.

- **Researchers:** daily by default; find mission-aligned defects, missing tests,
  performance, maintainability, security and documentation gaps. Use `create-issue`
  for actionable, deduplicated issues with motivation, evidence, criteria and code
  references—not PRs.
- **Dreamer:** daily; retain this recipe and repository profile in context. Monitor
  health, outcomes, efficiency and learning across the issue-to-merge lifecycle;
  collect bounded evidence before activation and observe read-only.
- **Dispatcher:** adapt Issue Monster; deterministically filter before activation,
  choose eligible/deduplicated issues, prioritize repository value and assign the
  selected backend.
- **Reviewers:** ready-for-review and follow-up events. Example:
  [Matt Pocock Skills Reviewer](../workflows/mattpocock-skills-reviewer.md)
  prefetches diffs/context, selects relevant skills and gives bounded,
  nonduplicative feedback. For ADR checks, see
  [Design Decision Gate](../workflows/design-decision-gate.md).
- **Finisher:** adapt PR Sous-Chef to filter stalled PRs, failed checks and
  unresolved feedback; coordinate bounded repairs without bypassing
  protections/capacity. See [PR Finisher guidance](pr-finisher.md) and
  [example](../workflows/pr-finisher.md).

Lifecycle: Researchers → issues → Dispatcher → coding agents → PRs → Reviewers →
Finisher. Separate selection from execution. Weekdays UTC gate new coding; CI, reviews
and repairs to existing sessions remain active on weekends.

Apply the [admission/publication pattern](#labelops-admission-and-publication-pattern)
to every backend: count all producers, fail closed on unknown capacity/CI, retain
durable claims and reject reruns from earlier attempts. Deduplicate repairs by PR
SHA/feedback key; one per unchanged key, two rounds max, then escalate.
Prompt/output limits are not locks.

## 4. Make Dreamer evidence-driven

Before implementing Dreamer, load the
[evidence and improvement policy](#dreamer-evidence-and-improvement-policy).
Keep observation read-only, guardrails frozen and changes human-reviewed.

## 5. Generate, validate, and document

Generate self-contained Markdown with supported triggers, read-only agent
permissions, scoped safe outputs, integrity/network policy and small budgets.
Use deterministic prefilters; avoid unnecessary dependencies.
Output `max` limits do not bound automatic failure/incomplete-run tracking issues.
`report_incomplete` activates failure handling even after exit 0.
Document `report-failure-as-issue` and `report-failed-jobs` (both default `true`),
and detection's `report-as-issue` separately; see
[runtime defaults](safe-outputs-runtime.md). Do not promise issue-free failures.

Compile every new/changed workflow; inspect locks, permissions, triggers, safe
outputs, MCP and CI behavior. Check links, syntax and existing tests. Include
bootstrap locks; runtime PRs still exclude them. Document profile, roles, policy,
auth, capacity, pause/resume and blockers. Do not dispatch at bootstrap; live tests
require explicit dry-run authorization and [live gates](debug-agentic-workflow.md).

If evidence, permissions or references are missing, stop the affected action,
finish safe independent work and report the gap. Claim readiness only after validation.

<!-- instruction-prefix-end -->

## Dreamer evidence and improvement policy

Use **Observe → Diagnose → Hypothesize → Experiment → Evaluate → Propose → Measure**.
Analyze health, failures, retries, timeouts, stalls, tokens, time, model/MCP calls,
cost, correctness, security and review quality. Correlate issues through merge or
abandonment only when IDs support attribution. Prefer structured deterministic
groups; use semantic clustering only when needed. Read prior experiments first;
missing evidence is unknown, not zero or success.

Follow [analysis and audits](analyzing-runs.md),
[optimization](optimize-agentic-workflow.md), [debugging](debug-agentic-workflow.md),
[experiments](experiments.md), [evals](evals.md), [graders](../skills/operational-value-designer/SKILL.md),
and [trace queries](../skills/otel-queries/SKILL.md).
CLI: `gh aw health`, `gh aw audit <base> <compare>...`.
With `tools.agentic-workflows: true`, use `health`, `audit`, `audit-diff`, `logs`,
`checks`, `status`, and `work-queue` where exposed. Never invent tools.
Keep Dreamer read-only: `compile` validates by default; writes require trusted
configuration and authorization.

Propose one reversible, human-reviewed change at a time through an actionable issue
and normal Dispatcher flow. Extend, consolidate or remove overlap before adding
specialists. Never change factory architecture directly. Freeze quality guardrails;
unavailable grader/eval judgments are not passes. Preserve history and measure
after approval.
## LabelOps admission and publication pattern

Use this minimal **offline-tested policy and job-wiring pattern**, not a generic
factory service or a ready-to-dispatch workflow. Implement repository-specific
trusted snapshot/claim storage before enabling it. Tests:
`python3 -m unittest discover -s .github/skills/agentic-workflows/tests -p 'test_repo_factory.py'`
and `go test ./pkg/workflow -run '^TestRepoFactoryPublicationPattern$'`.
These checks do not prove live credential access or authorize dispatch. The
selector covers new issue-to-draft work, not repairs to existing PRs.

### Trusted admission and durable claims

Run metadata-only admission before inference. Read policy/scripts from a trusted
default-branch revision, never PR-head code. Paginate every producer: reservations,
assignments (including those without PRs), native runs and open coding PRs
(including drafts and forks). Count each repository-qualified issue key once.
Keep this trusted metadata-only inventory separate from agent integrity: do not
lower the agent's configured `min-integrity` to inspect or act on fork PR metadata.
Resolve fork PR associations using base repository, head repository, branch and
explicit issue/claim records, not branch names alone; ambiguous associations or
incomplete visibility block admission. Required checks must be known on each
relevant PR's current head SHA; an empty checks response is not success.

Serialize admissions and repairs across all participating workflows in one shared
workflow-level concurrency group, `cancel-in-progress: false`, `queue: max`, held
through safe-output completion. Re-read state after acquiring it. Nonparticipants
can race; this is cooperative serialization, not an atomic global quota.

For label events, verify the label application actor has current repository
`write`, `maintain` or `admin` authority under repository policy. For scheduled or
manual recovery, re-read the issue timeline and current permissions to verify the
still-current authorization; a bot-applied label alone is insufficient. A trusted
dispatcher may relay a separately recorded maintainer approval bound to the issue,
label and policy revision. Unlabel/relabel or revoked approval invalidates it.

Persist a trusted claim **before** starting the worker, keyed by repository/issue,
with policy revision, authorization evidence, run ID **and run attempt**, state and
any resulting PR identity. Use authenticated durable storage (for example a
maintainer-controlled ledger), not agent text, artifacts alone or a label as a lock.
Re-read the committed claim; failed/unknown writes block inference. Any existing
unreconciled claim blocks new admission, **even with the same run ID**.
Keep claims after failures, timeouts and cancellations until verified worker
termination and PR reconciliation; TTL expiry alone does not release capacity.
Record publication identity before releasing a claim. A crash between PR creation
and recording it requires reconciliation, not replay.

The conservative policy is **one attempt per run**. Reject `github.run_attempt != 1`
at admission, agent activation and publication. A retry requires explicit maintainer
authorization, reconciliation of the old claim/remote work and a **new run**;
do not automatically retry on a new label or schedule. GitHub's
[failed-job and individual-job reruns](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs)
can reuse successful jobs' earlier outputs. Never trust a cached `allowed: true`
without checking the actual current attempt.

The following pure selector consumes a **trusted, freshly collected** snapshot.
`complete` covers pagination/associations; `ci_ok` covers required checks on current
SHAs; `active_keys` includes assignments/runs not represented by claims/PRs;
`claims` contains only unreconciled claims. Missing data denies admission.
The adapter must validate snapshot types and persist/read back a claim after
`admit`; this function itself neither authorizes labels nor writes a claim.

```python
def factory_allows(snapshot, phase):
    if phase not in ("admit", "publish"):
        return False
    required = ("complete", "authorized", "inference_ready", "publication_ready", "ci_ok")
    if any(snapshot.get(key) is not True for key in required):
        return False
    if phase == "admit" and snapshot.get("weekday") is not True:
        return False
    if snapshot.get("run_attempt") != 1:
        return False
    issue = snapshot.get("issue_key")
    if not isinstance(issue, str):
        return False
    issue = issue.lower()
    run = snapshot.get("run_id")
    if not issue or not run:
        return False
    if any(key not in snapshot for key in ("claims", "prs", "active_keys")):
        return False
    claims, prs = snapshot["claims"], snapshot["prs"]
    active_keys = [key.lower() if isinstance(key, str) else None for key in snapshot["active_keys"]]
    claim_keys = [claim["issue_key"].lower() if isinstance(claim.get("issue_key"), str) else None
                  for claim in claims]
    pr_keys = [pr["issue_key"].lower() if isinstance(pr.get("issue_key"), str) else None
               for pr in prs]
    if any(key is None for key in active_keys + claim_keys + pr_keys):
        return False
    if issue in active_keys:
        return False
    if any(key == issue for key in pr_keys):
        return False
    if any(not pr.get("head_repository") for pr in prs):
        return False
    own = [claim for claim, key in zip(claims, claim_keys) if key == issue]
    active = set(active_keys)
    active.update(claim_keys)
    active.update(pr_keys)
    if phase == "admit":
        return not own and len(active) < 3
    return (len(own) == 1 and own[0]["run_id"] == run
            and own[0]["run_attempt"] == snapshot["run_attempt"]
            and own[0]["state"] == "claimed" and len(active) <= 3)
```

### Current-attempt publication gate

Recheck authorization, claim ownership, capacity, duplicates and CI **after** the
agent/detection and immediately before publication. Emit `allowed=true` and
`attempt` only after a successful fresh check. Add **both** `safe-outputs.needs`
and `jobs.safe_outputs.if`: generated status-function conditions such as
`!cancelled()` can otherwise allow publication after a failed dependency.

This frontmatter fragment deliberately fails closed until trusted adapters replace
the two `exit 1` steps. Adapters output `allowed` and `attempt` via `$GITHUB_OUTPUT`;
never interpolate issue text into scripts. Keep the agent read-only, scope
`create-pull-request` to a draft with narrow `allowed-files` and
`exclude-lock-yml: true`, and retain the factory's three-item concurrency policy.

```yaml
safe-outputs:
  needs: [publication_recheck]
  create-pull-request:
    draft: true
    allowed-files: [src/**, tests/**]
    exclude-lock-yml: true
jobs:
  admit:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      issues: read
      pull-requests: read
      actions: read
      checks: read
    outputs:
      allowed: ${{ steps.check.outputs.allowed }}
      attempt: ${{ steps.check.outputs.attempt }}
    steps:
      - id: check
        run: exit 1 # Replace with trusted admission and durable claim adapter.
  agent:
    needs: [admit]
    if: >-
      github.run_attempt == 1 &&
      needs.admit.result == 'success' &&
      needs.admit.outputs.allowed == 'true' &&
      needs.admit.outputs.attempt == format('{0}', github.run_attempt)
  publication_recheck:
    needs: [admit, agent, detection]
    if: >-
      github.run_attempt == 1 &&
      needs.admit.result == 'success' &&
      needs.agent.result == 'success' &&
      needs.detection.result == 'success'
    runs-on: ubuntu-latest
    permissions:
      contents: read
      issues: read
      pull-requests: read
      actions: read
      checks: read
    outputs:
      allowed: ${{ steps.check.outputs.allowed }}
      attempt: ${{ steps.check.outputs.attempt }}
    steps:
      - id: check
        run: exit 1 # Replace with trusted fresh publication recheck adapter.
  safe_outputs:
    if: >-
      github.run_attempt == 1 &&
      needs.publication_recheck.result == 'success' &&
      needs.publication_recheck.outputs.allowed == 'true' &&
      needs.publication_recheck.outputs.attempt == format('{0}', github.run_attempt) &&
      needs.detection.result == 'success'
```

Compile and inspect the **generated** graph: `admit → agent → detection →
publication_recheck → safe_outputs`. Confirm detection is a dependency of the
recheck, all compiler detection/publication conditions remain ANDed with the
custom gate, and every enabled publication path is gated. Disable unnecessary
outputs; extra upload/custom publication jobs need equivalent guards. Do not edit
generated locks to inject a gate. Leave conclusion/failure reporting separate.
If the installed compiler cannot express this graph/condition, stop and upgrade
or propose only; adding `needs` alone is not a workaround.

Rechecks are not atomic with the subsequent API write: approval, capacity or CI
can change in that window. Cancellation does not roll back a PR or prove remote
work stopped. Keep claims and reconcile actual state; never promise exactly-once
publication, a hard global cap or cancellation-based capacity recovery.

### Validation cases

Test locally with synthetic snapshots and compiled locks before any live test:
authorized/unauthorized and bot-only labels; scheduled/manual recovery; absent
inference/assignment/publication credentials; three active work items with
duplicate producers; draft/fork PR associations (including ambiguity); missing CI
or an obsolete green SHA; duplicate/same-run claims; claim write/readback failure;
cancelled workers; and failed/skipped/cancelled rechecks. Full, failed-job and
individual-job reruns must block both inference and publication at attempt 2,
including when admission or recheck outputs from attempt 1 survive. Verify
approval-required CI and final-SHA checks separately under authorized live gates.
