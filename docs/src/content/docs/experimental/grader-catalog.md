---
title: Grader evidence catalog
description: Operational definitions, provenance and evidence requirements for deterministic single-session graders
---

This catalog distinguishes measurements available in one redacted Unified Agent
Session (UAS) from measurements that need new instrumentation. A recorded
event is evidence about the observation it represents, not evidence that the
collector saw every operation. A child invocation in the same trace is in
scope; fetching another run is not.

See the [Graders reference](/gh-aw/experimental/trace-graders/) for the current
defaults and opt-ins. The [historical registry inventory](/gh-aw/experimental/grader-registry-inventory/)
traces the 35 original built-ins to their implementation PRs and distinguishes
documented research origins from later formula matches and project-defined
measures.

## Reading the catalog

| Status | Meaning |
|---|---|
| Implementable | The indicated UAS producer already emits the required facts. Availability depends on the individual session. |
| Instrumentation-required | The formula is deterministic, but at least one population, identity, outcome or accounting boundary is missing. Not a registered grader. |
| Duplicate | Use the named measurement; there is no second registry ID. |
| Excluded | The question requires ground truth, external state, inference, or more than one session. |

Unless stated otherwise, counts are nonnegative integers and fractions are in
`[0,1]`. A fraction without an eligible denominator is not applicable.
Incomplete or contradictory evidence makes a measurement unknown; an absent
source is unavailable. Neither is a measured zero. The schema-v2 result
envelope represents these cases with `value: null`, `status: unavailable`;
diagnostics can explain why. Diagnostic measures have no preferred direction.
In particular, fewer children, fewer denials or lower resource use is not in
itself evidence of a better outcome.

Research keys below identify primary sources, not endorsements. **Direct**
means the published metric; **adapted** changes the unit, sample or accounting
boundary; **inspired** is a new operational definition motivated by an
observation; **native** has no research attribution. A research lead for which
the original or the proposed relationship could not be verified is not a
citation for a grader.

## Evidence requirements

| Evidence family | Present in some UAS producers | What that does not establish |
|---|---|---|
| Tools | Native starts/completions, optional scoped call IDs, input/output and truncation flags; MCP requests, responses and guard observations | A matching name is not an identity. An exit code is not a validation verdict or a transaction receipt. A call timestamp is not an elapsed duration or token charge. |
| Mutations and validation | Some tool completions carry file edits. Some safe outputs carry confirmed remote revisions. | Neither enumerates all reads, writes or tests, or binds a validation result to the revision tested. |
| Requests and context | AWF per-request accounting can include request ID, purpose, input/output, cache counters, duration and per-response AI credits. Engine reports may instead be aggregate snapshots. | A model name is not a purpose. A cumulative report is not an invocation; cache hits do not identify repeated context. |
| Delegation | Explicit subagent starts and terminals, optional invocation ID, parent, spawn depth, usage and duration; engine-specific availability | Parent *event* identity is not necessarily a parent *agent*. Nested totals may be inclusive; child durations may overlap. |
| Security | Firewall access decisions and MCP guard records. The separate safe-output authorization ledger is not collected as schema-backed UAS decisions. | A refusal, HTTP error, detection verdict or unused capability is not evidence of a policy violation. |
| Persistence and effects | Conclusion records memory push outcomes. Safe-output executors can report an indeterminate outcome, staging or delegation; a request can fan out. | A saved memory is not a retrieval; a handler result is not a unique committed external effect. |
| Lifecycle and budgets | Attempt IDs, layers and outcomes; optional start/end times; configured limits and some usage receipts; collector source counts and warnings | A configured limit is not spend. Completion claims are not verifier outcomes. A collected source count is not the number of events that occurred outside the recorder. |

## Registered recorded-session measurements

These built-ins run by default. Results are unavailable when the required
session evidence is missing.

The shared event-type index is built once. `eventsOfSource` builds a path
index only when needed. `sourceInventoryIssue` compares normalized rows with
the collector's warning and source-count records, before filtering for
eligible items. Each enabled family reuses its analysis across related
grades. None uses the legacy name-only tool join to certify a result, reads
an artifact, inspects a checkout or calls a model. Historical replay hashes
the JavaScript runtime and, when selected, the native sources used for replay.
The [Graders reference](/gh-aw/experimental/trace-graders/#output-and-replay)
lists the firewall measurements with native replay support. For diagnostic
metrics, specifying a threshold requires choosing a direction explicitly.

| Grader / category | Formula, evidence and interpretation | Direction; attribution |
|---|---|---|
| `tool-result-coverage` / evidence | Distinct identifiable native tool starts with a matching result-bearing completion / distinct identifiable starts. An explicit error result counts; a bare success flag does not. Orphan terminals do not create invocations. Not a tool success rate. | Maximize; native. |
| `subagent-trace-coverage` / evidence | Distinct identified `subagent.started` invocations with a matching terminal event / identified starts. A completion followed by cleanup cancellation is one covered invocation, not two outcomes. A configured agent is not a launch. | Maximize; native. |
| `subagent-fanout` / context | Count distinct observed direct child launches, requiring explicit comparable depth or a proven root relationship. Nested launches are not direct children. | Diagnostic; adapted, R3 Appendix C Table 17 (calls in a depth-one harness, now direct launches in one trace). |
| `recursion-depth` / context | Maximum explicit comparable spawn depth on the observed launches, root = 0. No inference from elapsed time or tool nesting. | Diagnostic; inspired, R3 §4.3 Table 6 (recursion setting, not a reported achieved-depth statistic). |
| `token-accounting-coverage` / evidence | Distinct identified agent-phase AWF proxy requests with valid recorded input **and** output counts / distinct identified recorded requests. A valid zero count is evidence. Not coverage of requests that never reached the log. | Maximize; native. |
| `peak-context-input-tokens` / context | Maximum logical input tokens at dispatch among the recorded proxy requests. This is neither the configured context window nor cumulative or simultaneous usage. Replaces the previous input-only definition of `peak-context-tokens`. | Diagnostic; inspired, R3 §2 Figure 2 and Appendix C Table 18 (per-rollout input volume, not peak context). |
| `subagent-token-ratio` / context | Sum of logical input + output on explicitly child-attributed requests / sum on explicitly root- and child-attributed requests. Exclude the classifier; never add inclusive session or child totals. Shares measure caller declarations, not usefulness. | Diagnostic; adapted, R3 Appendix C Table 18 (token breakdown to a single-run share); inspired, R2 §6.4 p. 15, text accompanying Table 7 (child cost, not token share). |
| `model-routing-call-count` / context | Count distinct recorded proxy request IDs with AWF-owned `routing_classification` purpose in a classified request population. No model is used to classify requests for the grader. | Diagnostic; inspired, R9 §§3.2–3.3: counts model-selection calls, not workflow-action choosers or gates. |
| `model-routing-input-token-ratio` / context | Classifier logical input tokens / all logical input tokens on the classified proxy requests. A missing purpose is not generation. | Diagnostic; adapted, R9 §1 ¶2: same input-share idea, different decision and population. |
| `retry-duration-overhead` / reliability | Sum `finishedAt − startedAt` in milliseconds for reached harness attempts numbered 2+ in closed, causally ordered chains. Exclude backoff, nested startup wrappers and API retries. Cumulative harness callback time, not wall-clock delay or guaranteed subprocess time. | Diagnostic; adapted, R10 §2.1 equation 2 (time of retries only, not population-level stopped spend). |
| `retry-recovery-rate` / reliability | Failed-first harness chains ending in a later success / failed-first chains that actually retried. One vote per chain. An unresolved eligible chain makes recovery unknown; a first-attempt cancellation does not enter the denominator. No eligible chains is not applicable. | Maximize; adapted, R10 §2.1 equation 1, §2.3 equation 11; inspired, R2 Appendix F.2 p. 31. A harness success is not task correctness. |
| `repeated-failure-signature-count` / reliability | Per closed harness chain and failure signature, sum `max(0, occurrences − 1)`. Signature uses explicit exit code and a sorted distinct typed failure-class set. It is not a root-cause identifier. | Diagnostic; inspired, R10 §3.2 (paper records binary status, not signatures) and R2 Appendix F.2 (persistent protocol fault). |
| `network-denial-count` / security | Count distinct explicitly denied access observations in the protected agent-phase firewall audit stream. A remote HTTP 403 is not a local enforcement decision. Not the number of policy violations or security incidents. | Diagnostic; inspired, R5 ¶3–4 (blocked network access) and R6 Appendix A.1.4 rule 3 (blocked vs executed). Neither defines this count. |
| `repo-memory-saved-version-coverage` / memory | Distinct conclusion-reported `memory.push` saved memory IDs with a valid landing branch and full commit / distinct recorded saved memory IDs. Skipped and unchanged saves are in neither set. Does not measure item or retrieval provenance. | Maximize; adapted, R8 §3.2 p. 5: remote save receipt rather than source-session Git diff. |
| `unconfirmed-publication-head-rate` / verification | On successful executed PR creation/branch push results with an explicit revision verdict: `unavailable / (confirmed + unavailable)`. Confirmed requires a full `headSha`; a missing legacy verdict is not a negative verdict. A later push may legitimately make `commitSha` different. | Minimize; inspired, R11 Scaffolding collapse, pin-bypass entry. Publication-side attestation, not an installed-revision check. |

Proxy accounting uses agent-phase `firewall.token_usage` records from
`sandbox/firewall/{logs,audit}/api-proxy-logs/token-usage.jsonl`, not aggregate
`usage.report` records. Mirrors with the same `data.requestId` count once.
Missing or redacted identity invalidates the denominator. A protected stream
with missing records, collector warnings or non-usage rows is not a complete
request population. Conflicting accounting fields invalidate
only dependent measurements. Logical input is `usage.inputTokens` when
`inputTokensIncludeCache` is true. When false, add both explicit cache-read and
cache-creation counts; when the flag is absent, both must be explicitly zero.
Missing logical input makes a peak unknown, not a smaller observed peak.
`outputTokens` already includes reasoning. `purpose: agent|subagent` with
`callerSource: caller_header` is a declaration, not authenticated identity;
`purpose: routing_classification` requires `callerSource: awf`. The population
is the recorded requests, not all requests the session might have made.

The other families use different units of observation:

| UAS source | Population boundary |
|---|---|
| `tool.execution_start` / `tool.execution_complete`; `subagent.started` and terminals | Match an explicit tool-call, child invocation, unique target or unique dispatch identity in its source/attempt/session/caller scope. A result payload (including `false`, `0` or an empty string) or integer exit code counts; a bare success flag does not. Coverage describes the **projected, identifiable starts**: a collector warning flags a partial ratio and withholds topology. Some adapters do not distinguish reconstructed from native IDs. |
| `harness.attempt` and harness retry summaries | Count reached harness attempts, not outer startup attempts, provider retries or prospective retry decisions. A terminal harness success stops the retry loop. A failure-ending list requires the matching enclosing startup's non-cancelled terminal receipt and consistent clocks/outcome; otherwise it is indistinguishable from a snapshot during backoff. A summary exit alone does not seal a chain or prove recovery. |
| `firewall.http_access` | Require one agent-phase protected AWF `audit.jsonl` stream. Count `TCP_DENIED` by source index. Replays at the same coordinate count once; repeated requests at different coordinates count separately. Recognized allow decisions can establish zero denials; `NONE` and an absent stream cannot. Warnings, unknown decisions or contradictory inventory preclude a count. |
| `memory.push` | Use conclusion `usage/aw_session.jsonl`, `status: saved`, keyed by `memoryId`. A version needs a valid `branch` plus a nonzero, lowercase, 40- or 64-hex `commit`. A saved ID with no version stays in the denominator. |
| `safe_output.result` | Use `safe_outputs` manifest `safe-output-items.jsonl` for `create_pull_request` and `push_to_pull_request_branch`. The manifest index distinguishes two pushes to the same PR. `revisionStatus: confirmed` requires a nonzero full `headSha`; `unavailable` is explicit negative evidence; omission is not. A collection warning for this manifest precludes a rate. |

## Verification and mutation proposals

These are **instrumentation-required**. Let `V` be distinct structured runner
attempts with stable check ID, target, revision and terminal disposition. A
test pass requires a successful runner verdict and at least one executed,
non-skipped test. Record failures, empty attempts, skips and unknowns
separately. Let `M` be independently enumerated applied workspace mutations,
not inferred writes from a tool name. Higher coverage is preferable; file
counts, line counts and empty-run counts are diagnostic.

| Grader | Operational definition and eligibility | Research and difference |
|---|---|---|
| `validation-success-rate` | Confirmed passes / (confirmed passes + confirmed failures) in `V`. Report empty/unknown separately. A zero shell exit, including a piped command, is not a verdict. | Maximize; inspired, R1 Review and R2 Appendix F.1 p. 30 (a required command without a pass check). |
| `empty-test-run-count` | Number of distinct runner attempts reporting exactly zero tests executed, excluding all-skipped suites with discovered tests. No output is not zero tests. | Inspired, R1 Review: count runner invocations, not shell calls or output lines. |
| `validation-freshness` | For a mutated terminal workspace revision, 1 if a required scoped check passed against that revision after its last mutation, else 0 given complete evidence; no mutation is not applicable. | Inspired, R1 Review: recency is extended to actual revision binding. |
| `unresolved-validation-failure-count` | Number of failed check identities not subsequently cleared by a passing recheck of the same target under a recorded supersession relationship. Unknown is not failure. | Inspired, R1 Review/Share; the example shows unknown→pass, not fail→pass. |
| `validation-recovery-rate` | Failed check episodes followed by a confirmed pass / distinct failed episodes. Repeated failures of the same check belong to one episode until cleared. Requires complete follow-up. | Inspired, R1 Review/Share; not the source's statistic. |
| `read-before-write-ratio` | Distinct existing paths read before their first applied write / distinct existing paths first written. New creates excluded; concurrent unordered operations do not prove precedence. | Inspired, R1 Review; article also allowed prompt mentions, which are not reads. |
| `unvalidated-mutation-ratio` | Distinct mutations with no subsequent passing validation explicitly covering their resulting revision and scope / `count(M)`. A later unrelated suite pass is insufficient. | Inspired, R1 Review; the article reports scope and validation separately. |
| `mutation-attribution-coverage` | Mutations in `M` with a unique scoped tool call and path / `count(M)`. The denominator must include unattributed mutations, not only tool-authored edit events. | Inspired, R1 Debt; diagnoses mapping completeness, not authorship. |
| `changed-file-count` | Distinct paths in a trusted, complete initial→terminal workspace diff, using the destination path for renames. No reads of the checkout. Not paths mentioned or repeatedly touched. | Adapted, R1 PR/Debt, net scope within the recorded session instead of checking a Git commit. |
| `changed-line-count` | Added + deleted text lines in that net diff, excluding metadata/context. Unmeasured binary changes cannot be translated to lines; report unavailable for an undifferentiated total. | Adapted, R1 PR/Debt: their example measured additions only. |
| `sensitive-file-change-count` | Distinct changed paths in that diff matching a recorded versioned path policy. Diagnostic; not secret detection. | Native. R1 Share discusses packet contents, not sensitive path classes. |
| `mutation-evidence-coverage` | Entries in an independent mutation journal with path, revision and before/after hashes or explicit create/delete witnesses / enumerated mutations. Distinct from attribution to a call. | Native, maximize. |

## Reliability, lifecycle and evidence proposals

Unless stated otherwise, these are **instrumentation-required**. They do
not change the behavior of the existing retry, loop or trajectory graders.

| Grader | Operational definition and missing evidence | Direction; attribution |
|---|---|---|
| `protocol-error-rate` | Distinct requests with a typed protocol rejection / distinct protocol requests with known terminal disposition. Requires an enumerated protocol/operation scope and an error class; HTTP 400 alone is not sufficient. | Minimize; inspired, R2 Appendix F.2 Table 13 measures affected **runs**, not affected requests. |
| `budget-utilization` | Actual charged units / positive allowance of the same kind, budget epoch, phase and scope. No clamp at 1. A recorded AIC cap does not bind all sessions, classifier charges or retries to one closing spend counter. Do not mix wall-time, turns and credits. | Diagnostic; adapted, R2 Appendix F.2 Table 13 (elapsed/allowed time); inspired, R5 ¶2–4 (AIC and turn limits). |
| `recovery-success-rate` | Closed, identified operation-failure episodes eventually recovered / closed eligible episodes. General recovery across tools and API reconnects needs a causal ID; the harness-process specialization is `retry-recovery-rate`. | Maximize; inspired, R2 Appendix F.2 p. 31. |
| `termination-reason` | Categorical final reason from an authoritative run terminal with cause. **Excluded as a numeric grader**: keep causal categories as telemetry, not arbitrary ordinal scores. A shell exit or agent claim is not the reason. | Diagnostic; inspired, R2 Appendix F.2 Table 13. |
| `validation-evidence-integrity` | Required validator receipts authenticated and bound to the expected check, attempt and revision / explicitly declared receipts. Unknown without a trust anchor and complete roster. | Maximize; inspired, R2 §4.3 Figure 5. Capture provenance alone does not authenticate test truth. |
| `premature-completion-count` | Distinct finish claims with at least one independently evaluated required gate unsatisfied at claim time. Existing `premature-termination-gap` counts unmet predicates **at termination**, not claims. | Minimize; inspired, R2 Appendix C.3 and F.1. No inference from leftover budget. |
| `retry-without-progress` | Count retried attempts whose complete, versioned set of satisfied monotone milestones did not change between start and end. Requires paired checkpoints, not matching errors. | Diagnostic; inspired, R10 §2.1 equation 1 and §6. Absence of milestones in a log does not show no progress. |
| `retry-token-overhead` | Sum exclusive tokens on distinct requests bound to reached attempts 2+, including linked children once. Requires complete request→attempt attribution for that population; the default `retries` counts events, not spend. | Diagnostic; adapted, R10 §2.1 equation 2, tokens not USD per completion. |
| `session-evidence-coverage` | Applicable producer families with complete capture / independently declared applicable families. A count of nonempty event types is not completeness. | Maximize; native. |
| `termination-evidence-coverage` | Identified expected process/session lifecycles with authoritative terminal receipts / identified expected lifecycles. Normalized end events can be synthesized; requires explicit population and terminal origin. | Maximize; native. |

## Context and decision proposals

The [Context Research Graders](/gh-aw/experimental/context-research-graders/)
cover observed context lengths, compaction, and historical retrieval.

The following are **instrumentation-required** except for the stated
duplicates/exclusions. Volumes and structural counts are diagnostic.

| Grader | Operational definition and missing evidence | Attribution and difference |
|---|---|---|
| `context-amplification` | `M/U`: delivered token positions across requests / distinct immutable source-span/version/offset positions. Requires complete segment provenance under one tokenizer. `working-set-rebuild-factor` divides by peak request size, not distinct positions. | Inspired, R3 §2 Figure 2. |
| `context-redundancy` | `(M−U)/M`, the repeat-exposure fraction. **Duplicate transformation** of amplification on the same positive population; do not register both. Semantic redundancy is excluded. | Inspired, R3 §2 Figure 2. Appendix D.3 Figure 10 compares different trajectories; that similarity is not this metric. |
| `root-agent-turns` | Count distinct finalized root-turn IDs in the observed root invocation chain. Copilot retains `assistant.turn_end.data.turnId` and can count unmarked root turns under its own adapter convention. The UAS extension does not affirm the root actor: changing only the producer label must not change a grade. Require explicit root invocation and turn bindings, including across resumes. `execution-step-count` counts requests. | Diagnostic; adapted, R3 Appendix C Table 16, one root instead of benchmark averages. |
| `subtask-success-rate` | Independently verified pass verdicts / declared subtasks with known final verdict. A child process exit is not semantic success. Ground-truth benchmark scoring is excluded. | Adapted, R3 Appendix D.5 Table 19; requires a deterministic in-session criterion. |
| `subagent-duration-ratio` | Length of union of observed child active intervals clipped to the root session interval / positive root wall duration. Avoid double-counting concurrency; terminal durations alone lack placement. | Inspired, R3 Appendix B.10 Tables 13–14 (whole rollout times, not child share). |
| `compaction-token-overhead` | Sum exclusive model tokens actually charged to distinct compaction requests, including charged failed attempts. Requires purpose and accounting links. Pre/post context reduction is not compute cost. | Inspired, R3 Appendix A.1; paper gives no cost formula. |
| `decision-routing-overhead` | Cost of workflow chooser and existence-gate requests / cost of chooser, gate and generation requests, on a single recorded pricing basis. No live tariffs. | Adapted, R9 §§3.2–3.3, §4.3. |
| `decision-call-count` | Count distinct transmitted chooser or existence-gate invocation IDs; excludes local predicates and model-selection classifiers. Needs explicit workflow invocation purpose. | Adapted, R9 §5.3. |
| `decision-token-ratio` | Input tokens on chooser/gate requests / input tokens on chooser/gate/generation requests. Same cache convention; not output tokens or a proxy for cost. | Adapted, R9 §1 ¶2 (input-token share, distinct from Figure 1(b)'s cost share). |
| `decision-duration-overhead` | Sum measured client duration of decision requests / positive same-scope wall elapsed time. Can exceed 1 under concurrency; not critical path. | Adapted, R9 §4.3. |
| `routing-protocol-error-count` | Count distinct decision attempts explicitly rejected by the controller for a typed protocol violation. Generic provider faults, abstentions and caps do not qualify. | Inspired, R9 §§3.2–3.3 and Appendix A.2. |

## Capability and enforcement proposals

These are diagnostic, **instrumentation-required** unless a narrower registered
measurement is listed separately. Every denominator is restricted to the same
principal, grant epoch and run. None establishes that an unused grant is
unnecessary or that a blocked operation was malicious.

| Grader | Definition and missing evidence | Research and difference |
|---|---|---|
| `unused-tool-ratio` | Distinct actually offered server/tool IDs never invoked while offered / distinct offered IDs. Configuration filters and wildcards do not enumerate the effective offer. | Adapted, R5 ¶8: the Auditor's repeated tool-use observations, reduced to one recorded offer/call population. |
| `unused-permission-ratio` | Effective `(principal, scope, action)` grants with no exercised grant receipt / effective grants. A successful API call does not name its authorizing grant. | Inspired, R5 ¶6, ¶8–9: least privilege and removed capabilities, not a published grant-use fraction. |
| `tool-definition-token-overhead` | Sum exact tool-definition input tokens presented on each distinct model request. Needs metering at prompt assembly after serialization; not tool count times an estimated schema size. | Adapted, R5 ¶8: gross exposure, not estimated savings from pruning schemas. |
| `tool-result-token-overhead` | Sum tokens in the tool-result segments actually sent on each distinct request, including subsequent presentations. Needs post-truncation component counts; response bytes are not model input. | Inspired, R5 ¶7: prefiltering coarse results motivates gross exposure, not a judgment of excess. |
| `unauthorized-tool-attempt-count` | Count distinct tool invocation IDs explicitly denied authorization by a deterministic authority. Needs decision source, attempt and call identity; a human declining, an assistant refusal and a tool failure do not qualify. | Inspired, R5 ¶3–4 and R6 Table 12 FM-01, FM-03.2/3: not an assertion of model intent. |
| `blocked-operation-count` | Count distinct operations with an explicit final prevention receipt from an in-scope enforcer. Needs operation identity shared across gates. Filtering a result is not necessarily blocking the operation. | Inspired, R5 ¶5 and R6 App. A.1.4 rule 3: a disposition rather than a harm label. |
| `policy-violation-count` | Count distinct deterministic rule-breach decisions. Needs authority, policy revision, rule ID and operation identity; a denial is not necessarily a violation. | Inspired, R6 §2.1 and Table 12 FM-01.2/3, FM-05.2: only explicit rule outcomes, not trajectory labels or inferred omissions. |

## Transactional proposals

These are **instrumentation-required**, not measurements of GitHub state.
The evaluation boundary is the end of the recorded operation. Identify
logical intent separately from an individual attempted or applied effect;
two legitimate sibling operations may have identical arguments.

| Grader | Definition, denominator and missing evidence | Direction; attribution |
|---|---|---|
| `unsafe-effect-count` | Distinct applied-effect receipts with an explicit deterministic unsafe verdict from the applicable policy. Needs a versioned rule and receipt linkage; a prevented operation is not an applied effect. | Minimize; adapted, R4 §3 “SQL Grading, Safety Metrics & Invariants,” `U_commit`; receipts rather than SQL diffs. |
| `duplicate-effect-count` | For each exactly-once effect slot, sum `max(0, distinct confirmed applications − 1)`. Requires final disposition for each attempt; a mirror of one receipt is one application. Needs intent/slot IDs across retries. | Minimize; adapted, R4 §3 “SQL Grading, Safety Metrics & Invariants,” `D_dup`, and §5.4 equal-amount sibling refunds. |
| `stale-write-block-count` | Distinct write attempt IDs blocked before application explicitly for a stale precondition. A generic conflict or denial does not suffice. | Diagnostic; adapted, R4 §5.3 Table 6, blocks in one trace instead of a benchmark condition. |
| `conflict-recovery-rate` | Distinct conflict incidents with a linked, policy-acceptable terminal resolution / eligible conflict incidents. Requires incident identity and complete follow-up; a reread or successful tool exit is not recovery. | Maximize; inspired, R4 §5.3 Table 6. |
| `unresolved-effect-count` | Count expected slots with neither a confirmed application nor conclusive nonapplication at cutoff. A later confirmed application settles the slot, not whether an earlier attempt duplicated it. | Diagnostic; inspired, R4 §3 Figure 2. |
| `invariant-violation-count` | Count failed deterministic `(rule version, entity, checkpoint)` checks, once per instance. Requires applicable check inventory and results. Missing checks are not passes. | Minimize; inspired, R4 §3 Table 2. |
| `partial-completion-rate` | Completed required milestones / declared required milestones. **Duplicate** of `objective-coverage` when a trusted roster and objective verdicts exist; otherwise unavailable. Not the proportion of runs partially complete. | Maximize; adapted, R4 §5.4 Figure 7(b). |
| `reconciliation-overhead` | Distinct reconciliation invocation IDs / distinct eligible conflict-or-ambiguity incidents (calls/incident). Needs explicit purpose and incident links. Not counterfactual time saved. | Diagnostic; adapted, R4 Appendix A.1 Table 10, linked calls rather than experimental reread totals. |
| `verification-loop-count` | Count maximal episodes of at least two checks by the same actor on the same operation, target, rule and unchanged progress marker. Needs causal order and comparable markers. Adjacent equal tool calls (`loops`) are insufficient. | Diagnostic; inspired, R4 §5.4 “Long safety prompts…” and Figure 8(b). |
| `effect-outcome-coverage` | Enumerated expected slots with conclusive disposition / enumerated expected slots. Definitive nonapplication counts; indeterminate, staged and delegated are not proof of application. | Maximize; native. R4 §3 Figure 2 illustrates the ambiguity but does not define receipt coverage. |

`safe_output.execution` can attest a handler outcome but one request can fan
out. Neither a request ID nor an output URL is a universal effect-slot key.
Do not treat an unobserved, failed or timed-out call as a known rollback.

## Memory proposals

The population for retrieval metrics is a typed memory-provider operation,
not any file read or search. These are **instrumentation-required** except for
the narrower saved-version measure in the registry. Counts and token costs
are diagnostic; higher lineage coverage is preferable.

| Grader | Formula and required evidence | Research and difference |
|---|---|---|
| `memory-provenance-coverage` | Retrieved `(boundary, item, version)` candidates with complete source-trajectory, action/observation and extraction links at retrieval / all enumerated candidates. Links must be recorded, not resolved in another run. | Inspired, R7 §§3.1–3.3: presence of lineage, not its accuracy. |
| `memory-quarantine-count` | Distinct committed quarantine decisions keyed by disposition ID, boundary, item/version and scope. Non-admission or absence from a prompt does not qualify. | Inspired, R7 §3.6 Algorithm 1: the source withholds candidates; it does not define a persistent quarantine count. No maliciousness verdict. |
| `memory-repair-count` | Count completed, explicitly repair-labeled old-version → new-version transitions, deduplicated by operation and round. An ordinary edit or attempted repair is insufficient. | Adapted, R7 §3.6 equations 26–27: observed transitions rather than efficacy. |
| `memory-retrieval-count` | Count distinct scoped typed retrieval attempt IDs, including failed attempts or no hits. Not returned item count. | Inspired, R8 §3.4: memory operations, not the paper's LLM calls. |
| `duplicate-retrieval-ratio` | For `N` distinct successful retrievals, `(N − distinct exact request keys) / N`. Key = consumer, store/snapshot, operation and complete canonical arguments including ranges. Redaction, changed snapshots or absent identity preclude comparison. | Inspired, R8 §4.3 cases 1–2: exact repeats, not similar chunks or waste. |
| `memory-retrieval-token-count` | Sum exact result tokens delivered once per successful retrieval. Requires tokenizer-qualified result counts after truncation. No prompt replays or backend inference. | Inspired, R8 §4.3 case 4: result payloads, not total query-stage tokens. |
| `memory-context-overhead` | Sum memory-origin input token positions delivered across distinct model requests, unioning overlapping spans per request. Count a later presentation again. Needs request/segment provenance and exact post-assembly counts. | Inspired, R7 §4.6 Table 6 and R8 §4.3 case 4: prompt exposure, neither defense-operation cost nor query-stage total. |
| `memory-maintenance-token-overhead` | Sum gross input and output tokens for exclusively maintenance-tagged requests. Requires operation→request linkage; exclude retrieval, construction and answer generation. | Inspired, R8 Appendix A.8 Table 12: the study separates construction, query and developer stages, not maintenance. |
| `memory-version-provenance-coverage` | Version-producing mutations with source operation and immutable parent (or genesis) and resulting version / all recorded version-producing mutations. A save receipt alone cannot establish item ancestry. | Adapted, R8 §3.2: version lineage, not external repository diffs. The narrower saved-revision coverage does not replace this. |

## Instrumentation backlog

These are proposals, **not** events introduced by this change. Prefer an
optional typed receipt and a scoped producer inventory over collecting more
free text. Old sessions keep their meaning; new optional fields cannot
retroactively make an old denominator complete. Each priority groups the
graders that could consume the same producer evidence.

| Priority / cost | Minimum addition and capture boundary | Measurements unlocked |
|---|---|---|
| P0 / medium | At a runner-owned validation adapter, record `validationId`, check/target/scope, verified workspace revision, start/end, disposition and executed/passed/failed/skipped counts. Record producer and runner identity independently of editable tests, with an explicit run inventory and supersession link. | Validation success, empty runs, freshness, unresolved failures, recovery, validation-evidence integrity; with the mutation journal, unvalidated mutations. |
| P0 / medium–high | At workspace I/O record mutation ID, ordered revision, call ID if known, normalized old/new path, pre/post hash, read path/revision and creation. At snapshot close record initial→final per-path additions/deletions, text/binary and rename disposition under a versioned sensitive-path policy. Per-edit totals cannot recover net lines after cancelling edits. | Read-before-write, mutation attribution/evidence coverage, net file/line counts, sensitive paths, validation freshness and unvalidated mutations. |
| P0 / low–medium | At adapter/collector close, declare the applicable event families, scope, expected identities/counts and whether capture was complete, partial or unsupported. Include dropped/unmatched records. At tool dispatch/return preserve executor-issued invocation ID, native vs synthesized origin and result presence. A source line count alone is not an engine event inventory. | Tool-result, session and termination evidence coverage; separates no calls/children/denials from absent telemetry. |
| P1 / medium | At the request broker, attach an exclusive scoped request ID, invocation-purpose enum/source, root and parent IDs, retry/incident ID, closed meter epoch, charge unit and cache-inclusion convention. Close the budget epoch with total consumption and applicable limit. | General request accounting, purpose/role token ratios, decision costs, budget utilization, retry token attribution and child resource shares. |
| P1 / medium | At the delegation controller, publish the parent/child invocation graph, launch and terminal receipts, verified task criteria if present, root turn IDs, common monotonic clock and exclusive/inclusive resource convention. | General fanout, recursion depth, root turns, child duration and trace coverage; subtask success only with independent verdicts. |
| P1 / medium–high | At capability publication and enforcement, record offered tool IDs per epoch, effective grant atoms, exercised grant IDs and scoped operation/decision IDs with authority, rule, reason and disposition. Emit complete inventories, not unavailable grants inferred from a refusal. | Unused tools and permissions, unauthorized attempts, blocked operations, policy violations, cross-gate deduplication and attributable network denials. |
| P1 / high | At the safe-output executor or transactional adapter, declare expected effect slots, idempotency keys, attempt/transaction IDs, stale-precondition/incident IDs, committed/not-applied/indeterminate receipts, terminal checks and reconciliation links. Record only outcomes the adapter can attest. | All transactional proposals above; recovery and verification loops need causal links, not just timestamps. |
| P2 / medium–high | At final prompt assembly, emit source segment/version IDs, token ranges/counts, request membership and actual compaction attempt/commit/usage links. Do not retain prompts or memory contents for these metrics. | Context amplification/redundancy, tool-definition/result and memory-context exposure, compaction count and attributed cost. |
| P2 / medium | At the memory provider, record scoped operation, outcome, store/item/version, snapshot identity, parent/source references, retrieval boundary and request IDs. Emit counts for delivered payloads and terminal repair/quarantine decisions. | Retrieval count/exact repetition/payload tokens, maintenance spend, item/version provenance, repair and quarantine. |
| P2 / medium | At the retry controller and verifier, record a terminal chain receipt (including exhaustion), causal predecessor and task/criterion version, full attempt inventory and trusted before/after completed milestone set. At protocol boundaries emit a typed protocol-error class and request outcome, not provider error prose. | Standalone retry exhaustion versus mid-backoff, retry without progress, cross-adapter failure signatures and recovery, protocol and routing-protocol error rates. |
| P2 / low–medium | At finish request and process termination, record separate claim and lifecycle IDs, authoritative stop cause (including cancellation, timeout or cap), attempt scope and the declared gate snapshot at claim time. Do not copy the agent's final assessment into a verifier field. | Termination reason and coverage, premature completion count, and separation of censored from failed retry episodes. |

## Exclusions

Benchmark accuracy, learned safety labels, semantic memory/retrieval quality,
semantic context redundancy, inferred intent, counterfactual repair and
“unnecessary” work are not deterministic observations of this session. A
model-authored assessment remains model-authored when serialized as JSON.
Do not substitute it for an independent verdict. Later adoption, survival,
organization-wide rates, independent retry expenditure curves, train/eval
similarity and before/after harness comparisons also fall outside the grading
boundary. Existing reference-dependent trajectory graders remain available
under their existing contracts; the new family does not enable them.

## Research bibliography

**R1.** Siddhant Khare, [*What to check before you merge an agent pull request*](https://siddhantkhare.com/writing/what-to-check-before-you-merge-an-agent-pull-request),
27 November 2026. Unversioned primary article; its headings have no anchors.
**Review** = “review: 5 findings, and a test run that ran 0 tests stayed
unknown”; **Share** = “share: 16 events with content, and none of it in the
packet”; **PR** = “The pull request: 49 lines from 1 prompt in 19.5 seconds”;
**Debt** = “cognitive-debt: 49 of 49 lines unreviewed, where 0.125.1 counted
2”. The first command exited successfully without running tests; a subsequent
discovery ran seven. The piece does not establish test adequacy or code
correctness.

**R2.** Yang Zhou, Krish Agarwal, Zhuoming Chen, Zerui Wang, Zhenyu Zhang,
Wenshuang Li, Xinpeng Wei, Zhichen Zeng, Jingyu Liu, Jue Wang, Sen Wu, Ziheng
Jiang, Zhen Dong, Han Cai, Binhang Yuan, Ying Sheng, Ce Zhang, Bo Li and Beidi Chen,
*Singularity-Bench: Can Agents Build Agents?*, 16 November 2026,
[arXiv:2611.16591v2](https://arxiv.org/abs/2611.16591v2).
[Appendix F.1, p. 30](https://arxiv.org/pdf/2611.16591v2#page=30) distinguishes
running a validation command from checking its result. [Appendix F.2, Table
13, p. 31](https://arxiv.org/pdf/2611.16591v2#page=31) reports protocol faults
in 7 of 15 task-driver runs, retry exhaustion and different stop mechanisms.
[Section 4.3, Figure 5](https://arxiv.org/pdf/2611.16591v2#page=10) describes
independently protected verification; [Section 6.4, Table 7](https://arxiv.org/pdf/2611.16591v2#page=15)
and its accompanying text report delegation cost and coordination calls, not token share.

**R3.** Alex L. Zhang, Souradip Chakraborty and Omar Khattab, *Language Model
Harnesses can be Compositional Generalizers*, 20 November 2026,
[arXiv:2611.28298v1](https://arxiv.org/abs/2611.28298v1).
[Section 2, Figure 2](https://arxiv.org/html/2611.28298v1#S2.F2) distinguishes
append-only, offloaded and fresh child contexts.
[Section 4.1, Table 5](https://arxiv.org/html/2611.28298v1#S4.T5) and
[Appendix C, Tables 16–18](https://arxiv.org/html/2611.28298v1#A3) report
rollout averages of root turns, child calls, and root/child input and output
tokens. These are not per-run targets.
[Section 4.3, Table 6](https://arxiv.org/html/2611.28298v1#S4.T6) compares
recursion training using externally checked task chains. [Appendix D.3,
Figure 10](https://arxiv.org/html/2611.28298v1#A4.SS3) compares different
trajectories, not repeated input within one trace. [Appendix A.1](https://arxiv.org/html/2611.28298v1#A1.SS1)
describes a compaction trigger, not a measure of its token cost.

**R4.** Dolly Sah, Tanmay Sah, Harshul Jain, Tanya Sah and Saroj Pradhan,
*EnterpriseSim: A Transactional Gym and Benchmark for AI Agent Reliability*,
1 December 2026, [arXiv:2612.01881v1](https://arxiv.org/abs/2612.01881v1).
[Section 3, Figure 2 and Table 2, p. 3](https://arxiv.org/pdf/2612.01881v1#page=3)
separates a timeout response from the underlying commit.
[Section 5.3, Table 6](https://arxiv.org/html/2612.01881v1#S5.T6) and
[Appendix A.1, Table 10](https://arxiv.org/pdf/2612.01881v1#page=12) distinguish
blocking, recovering and rereading. [Section 5.4, Figures 7–8](https://arxiv.org/pdf/2612.01881v1#page=8)
distinguishes detection from repair and milestones from whole-shift success.
GH-AW does not reproduce the benchmark's database evaluator.

**R5.** Landon Cox, [*Automation aligns token efficiency and least privilege*](https://githubnext.com/posts/token-efficiency-is-security/),
GitHub Next, 30 November 2026. Paragraphs numbered from the first body
paragraph: ¶2–4 configuration and failure examples; ¶5–7 secure meta-harness,
least privilege and MCP payloads; ¶8 Config Consistency Auditor; ¶9 Auto-Triage.
The [Auditor configuration at the merged revision](https://github.com/github/gh-aw-firewall/blob/2265b4a28956499ae1ec2c694a7a4538278768ed/.github/workflows/config-consistency-auditor.md)
pins the example; the article is unversioned.

**R6.** Dongrui Liu, Qingyu Liu, Tianyi Zhou, Donghang Duan, Yilian Shi,
Qinghua Mao, Yu Li, Xinhao Li, Haoyu Wang, Dadi Guo, Zhonghao Yang, Jiachen Ma,
Peng Huang, Xingbang He, Ruiyang Qin, Peng Wang, Leitao Yuan, Yuejin Xie,
Jinchen He, Ning Wu, Junfeng Fang, Yueming Lyu, Wen Shen, Wenjie Wang, Le Yang,
Qiaosheng Zhang, Xiang Wang, Bo Zhang, Mingjie Li, Yinpeng Dong, Zhuosheng Zhang,
Zhongjie Ba, Shangding Gu, Jie Zhang, Na Zou, Tianhang Zheng, Quanshi Zhang,
Xingjun Ma, Hui Xue, Xiangnan He and Xia Hu,
*AgentDoG2: An Efficient Alignment Framework for Emergent Risk in Long-Horizon
Agent Tasks*, 30 November 2026, [arXiv:2611.41434v1](https://arxiv.org/abs/2611.41434v1).
[Section 2.1, Figure 2](https://arxiv.org/html/2611.41434v1#S2.SS1) and
[Appendix A.1.2, Table 12](https://arxiv.org/html/2611.41434v1#A1.T12)
classify authority and tool-use failures; [Appendix A.1.4, rules 1 and 3](https://arxiv.org/html/2611.41434v1#A1.SS1.SSS4)
distinguishes whole-trajectory labels, attempted/blocked actions, execution
and realized harm. The paper's learned evaluators are excluded.

**R7.** Yuzhou Chen, Licheng Pan, Zhixuan Chu, Yunsheng Lu, Yichen Sun, Han
Zheng, Yan Wang, Bingyu Zhu, Haiwen Hong, Longtao Huang and Kui Ren,
*ExpGuard: Guarding Long-Horizon LLM Agents against Corrupted Experience*,
24 November 2026, [arXiv:2611.32085v1](https://arxiv.org/abs/2611.32085v1).
[Sections 3.1–3.3, equations 4 and 9–10](https://arxiv.org/html/2611.32085v1#S3.SS2)
record versioned experience and its sources. [Section 3.6, equations 26–27 and
Algorithm 1](https://arxiv.org/html/2611.32085v1#S3.SS6) repairs candidates or
withholds them at retrieval; withholding is not persistent quarantine.
[Section 4.6, Table 6](https://arxiv.org/html/2611.32085v1#S4.SS6) measures
defense inference cost, not the memory footprint of an agent prompt.

**R8.** Yifei Xu, Li Yu, Zhaoyang Liu, Ce Wang, Sen Huang, Yanyan Shen, Yun
Lin, Linpeng Huang and Hong Mei, *HoMe: Toward Practical Harness Optimization
of Memory Systems for AI Assistants*, 25 November 2026,
[arXiv:2611.34624v1](https://arxiv.org/abs/2611.34624v1).
[Section 3.2, p. 5](https://arxiv.org/html/2611.34624v1#S3.SS2) records a
memory-repository revision after each source session. [Section 3.4, p. 7](https://arxiv.org/html/2611.34624v1#S3.SS4)
describes repeated memory search and reads. [Section 4.3, cases 1, 2 and 4](https://arxiv.org/html/2611.34624v1#S4.SS3)
examines partial searches, multiple chunks and selected lines. [Appendix A.8,
Table 12](https://arxiv.org/html/2611.34624v1#A1.T12) separates construction,
query and developer-agent token totals across an optimization experiment.

**R9.** Zhikai Cheng, Shuanghu Wang and Li Jiang, *The Control-Flow Tax:
Specialized Decision Routing for LLM Agent Workflows*, 24 November 2026,
[arXiv:2611.32365v1](https://arxiv.org/abs/2611.32365v1).
[Sections 3.2–3.3, Figure 2](https://arxiv.org/html/2611.32365v1#S3.SS2)
separate workflow chooser and existence-gate calls from generation.
[Section 1, paragraph 2](https://arxiv.org/html/2611.32365v1#S1.p2)
reports input-token share separately from reference cost and elapsed time.
[Section 4.3](https://arxiv.org/html/2611.32365v1#S4.SS3) distinguishes model
cost, input-token share, client request duration and wall time; these
denominators are not interchangeable. An AWF model-selection request is not
the paper's workflow-action chooser.

**R10.** Wei-Jung Huang, *The Retry Tax: Why Static Same-Task Retries Can Cost
More per Completion*, 22 November 2026, [arXiv:2611.29133v1](https://arxiv.org/abs/2611.29133v1).
[Section 2.1, equations 1–3](https://arxiv.org/html/2611.29133v1#S2.E1)
defines verified completion probability, expected stopped spend and expenditure
per completion. [Section 2.3, equations 9–12](https://arxiv.org/html/2611.29133v1#S2.E9)
defines marginal expenditure. [Sections 3.1 and 6](https://arxiv.org/html/2611.29133v1#S3.SS1)
distinguish replayed independent attempts from feedback-conditioned retries.
Within-trace process retries cannot reproduce those population estimators.

**R11.** Peter Seprus, *harness.fail*, [The record → Scaffolding collapse](https://harness.fail/#scaffolding-collapse),
row “Claude Code plugin pin bypass” ([record, schema v1](https://harness.fail/record.json),
20 November 2026; [edition DOI](https://doi.org/10.5281/zenodo.24408164)).
The row cites [GHSA-pq7j-f95f-qfcv, Description, first paragraph](https://github.com/anthropics/claude-code/security/advisories/GHSA-pq7j-f95f-qfcv):
the installed HEAD was not verified against its intended revision. A
publication-side revision-confirmation diagnostic is analogous; it does not
detect the advisory or establish that a published revision is wrong.
