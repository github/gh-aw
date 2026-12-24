---
title: UAS DTW Specification
spec: true
description: Deterministic, bounded, multidimensional comparisons of two Unified Agent Sessions and their observable differences.
sidebar:
  order: 1373
version: "1.0.0"
status: Draft
publication_date: "2026-12-24"
editors:
  - name: GitHub Agentic Workflows Team
    organization: GitHub
---

# UAS DTW Specification

**Version**: 1.0.0<br>
**Status**: Draft<br>
**Publication Date**: 2026-12-24<br>
**Editors**: GitHub Agentic Workflows Team (GitHub)<br>
**This Version**: [uas-dtw-specification](/gh-aw/specs/uas-dtw-specification/)<br>
**Latest Version**: This document

## Abstract

UAS DTW compares two [Unified Agent Sessions (UAS)](/gh-aw/specs/unified-agent-session-specification/) by aligning ordered projections of observable events. It reports a vector of dissimilarities, coverage and direct differences. It does not judge intent, task quality, correctness or safety.

## Status of This Document

This is a GitHub Agentic Workflows project draft, not a W3C standard. Sections 1–6 are normative. MUST, SHOULD and MAY have the meanings in [BCP 14](https://www.rfc-editor.org/info/bcp14). Sections 7–9 are informative.

## 1. Inputs and identity

Comparators MUST accept two authorized arrays of UAS events, left (baseline) and right (candidate), plus an explicit profile. Each record has a namespaced `type`, object `data` and object `provenance`. Consumers MUST validate serialized inputs before comparison. [Audit](/gh-aw/reference/audit/) reads the full run artifact, validates format 1 and any checkpoint against the original bytes, then applies the existing legacy normalization. An invalid session is an error, not an empty trace. A checkpoint is not an authorization grant.

The trace identity is its side within the pair and, when available, decimal `workflow.info` run ID and attempt from the collector's workflow metadata. Callers MUST bind repository, host, retention and artifact identity outside the report. Engines need not match. A reference is the zero-based index in that side's input array, including the header if present. Comparators MUST preserve array order, including ties and untimed events, and MUST NOT merge native clocks, sort by ID or fetch omitted evidence.

When legacy normalization expands a record, every derived observation MUST reference the same retained input position. Audit counts retained records, not expanded observations. Paths can therefore repeat a source index even for distinct observations.

The root excludes identified child events. For agent records, top-level `agentId` takes precedence over `data.agentId`. The payload value `main` denotes the root unless an explicit child invocation or parent tool identifies a branch. For `subagent.started`, `data.parentId` and `data.agentId` identify the caller; the envelope's `parentId` instead links events. Scope child keys and parent lookup by component, phase, path, session, conversation, attempt and startup attempt. Conflicting parents within one scope are an error. Within that scope, resolve a parent tool ID to a child only when exactly one child has that launcher `toolCallId`. Without a lifecycle record, retain the explicit `parentToolCallId` or `parentToolUseId` even if the child ID is known.

Compare branches only on equal observed agent and parent keys, without guessing equivalence by position. Emit root first, then branches by first left observation, then unmatched right branches by first observation. A missing branch has no distances. IDs local to unrelated runs will often not match. Unscoped firewall traffic remains run-level evidence, not attributed child traffic.

## 2. Alignment

For nonempty sequences of lengths `n,m` and finite nonnegative local cost `c`, compute in binary64:

```text
D(0,0) = 0
D(i,0) = D(0,j) = infinity                         for i,j > 0
D(i,j) = c(a[i],b[j]) + min(D(i-1,j-1), D(i-1,j), D(i,j-1))
raw-v1         = D(n,m)
sum-lengths-v1 = D(n,m)/(n+m)
```

An admissible path MUST start at `(1,1)`, finish at `(n,m)` and advance one or both coordinates by one at each step. Among equal predecessors choose diagonal, then advance left, then advance right, even if the implementation transposes storage. `pathLength` counts pairs, not transitions. Without a window all cells are admissible. An explicit integer Sakoe–Chiba radius `w >= 0` excludes cells with `abs(i-j)>w`; excluded costs are infinite. An unreachable endpoint MUST NOT widen the band.

The generic engine defines two empty sequences as raw and normalized zero with length zero; exactly one empty sequence has no path. Section 4 overrides this for evidence. Negative, nonfinite or overflowing final costs are errors. An optional finite raw cutoff MAY abandon when an entire row exceeds it or the endpoint exceeds it: every continuation has nonnegative cost. Equality is accepted. Abandonment returns an error, never a partial distance.

DTW is a dissimilarity, **not a metric**. Symmetric costs and symmetric constraints yield symmetric raw and sum-normalized distances, not necessarily mirrored paths. Repeating identical zero-cost steps in an otherwise matching unrestricted sequence can cost zero. This does not imply invariance for arbitrary mismatching traces or a tight band. Neither triangle inequality nor identity of indiscernibles is required. For local costs in `[0,1]` the path contains at most `n+m-1` cells and sum normalization is below one. Generic costs have no such bound. No similarity or universal composite is defined.

## 3. Profiles and projections

The `behavior`, `network`, `security` and `execution` projections and their namesake profiles are version 2. `full` is version 2 and selects all rows below in order. `model` and `efficiency` select `model` and `resources` respectively. Other projections and profiles remain version 1. No profile applies weights. All profiles retain static context, independent security observations and retry counts. A channel requires at least one selected observation on each side for a distance.

| Channel | Evidence and comparison |
| --- | --- |
| `behavior` | Agent-phase agent `tool.execution_start` in issue order. Compare canonical operation, MCP server, resource, access, argument shape and matched result. Match completions FIFO by nonempty `toolCallId` within branch, component, phase, path, session, conversation, attempt and startup attempt. Boolean `success` takes precedence over `isError` or non-null `error`; no result is a distinct unknown. Never infer a successful call from a request. |
| `model` | Agent-phase `model.resolution`, `firewall.model_routing`, `firewall.token_usage`, `usage.report`, `subagent.configured`, `subagent.request`, `assistant.message`, `context.inference` and `tool.execution_start` with model or selection evidence. Compare recorded model, requested model, effort, engine, role, stage, selection source, fallback, routed flag and outcome. Family labels are fixed prefixes, not model resolution. Count adjacent changes of known model IDs. Multiple sources may observe one decision. |
| `network` | Agent-phase firewall `firewall.http_access`: compare lowercased host identity internally, method, decision, status and explicit protocol/policy if supplied. Ignore `NONE`/`NONE_NONE`; `TCP_DENIED` and explicit block/deny labels are denials; tunnel, hit, miss, refresh and explicit allow labels are allows. Unknown decisions remain unknown. `firewall.upstream_error` compares `httpStatus` (legacy fallback `status`), error code and provider. It is a failure, not a policy denial. No protocol or retry is inferred from a port or duplicate requests. |
| `security` | MCP guard blocks, integrity denials and DIFC filtering, detection verdict and threat flags, admission and daily credit decisions, safe-output errors and executions, explicit permission denials, assistant refusals and runtime container evidence integrity. Compare type and recorded decision fields. Each `session.result.permissionDenials` element is separate evidence. Compare tool, input, permission, reason and decision, not run-local call IDs. `mcp.integrity_denied` requires an agent-phase MCP `mcp.rpc.response` from `mcp-logs/rpc-messages.jsonl` with `integrityBelowMinimum: true`. |
| `resources` | Agent-phase measured request usage and tool completion durations; see below. |
| `execution` | Session initialization, messages or observed turn boundaries, compaction, subagent lifecycle and dynamic task notifications, durable restore/resume, continuation requests, native retries, harness attempts and decisions, execution and job results. Compare event type, phase and recorded status, outcome, result, conclusion, exit and error classifications. Messages are not a provider-independent count of turns. |
| `outcome` | Direct `ordered-equality-v1`: zero for equal lists of outcome tuples, one otherwise. Compare safe-output request/result/execution/error type, disposition, staging and artifact evidence, session/task status, execution failure categories and job outcomes. Neither a request nor a staged result proves publication. No path or warping. |

`session.result` counts toward execution and outcome only with explicit disposition evidence such as a status, exit code or nonempty error list. Compare error presence, not free-form error contents. Usage snapshots, turn counts, elapsed time and cost alone MUST NOT imply a terminal result. Both `agent` and `usage` components can supply agent-phase `usage.report` model observations.

The [channel registry](https://github.com/github/gh-aw/blob/main/pkg/uasdtw/channels.go) defines exact field aliases and source-component selectors. Unless otherwise stated compare projected tuples by equality (zero equal, one unequal). JSON object key order is insignificant. Unknown extensions do not become new channels.

### Behavioral canonicalization

Case-fold tool names; collapse read/view tools to `file.read`, edit/write tools to `file.write`, search tools to `code.search` and recognized PR creation tools to `pull_request.create`. Shell tools use top-level `command`, then `input.command`, `input.cmd` or string input. Unknown tool names remain private equality keys. Shape distinguishes absent, object, empty object, string, array, scalar and command. Shape and server can distinguish two wrappers even for the same operation.

Behavior v2 MUST parse shell syntax without executing commands, expanding words or accessing filesystem targets. Accept at most 8,192 bytes, 32 simple calls and 32 levels of statement nodes per parsed program. Unwrap at most two nested literal invocations of `bash` or `sh` (bare, `/bin/` or `/usr/bin/`) with exactly one of `-c`, `-lc`, `-cl` and one script argument. Check **every** argument for literal syntax after quote removal. Assignments, expansions, substitutions, loops, negation, background execution, unsupported syntax, parse failures and exceeded bounds make the call `unknown`. Only literal diagnostic redirections `2>&1` and `2>/dev/null` are ignored. Other redirects are unsupported.

Keep one observation per UAS tool start. For a compound program, compare the ordered operation labels and connectors, not raw operands. Distinguish sequential lists (semicolon or newline), conditional lists (`&&`, `||`), pipelines (`|`, `|&`) and nested shell boundaries. These are syntactic operations, not claims about which conditional branch ran. A known compound is `shell.sequence`; an unrecognized literal utility makes the compound `unknown` but retains the known operations and connectors. When two sequences differ, explain the first differing operation or connector, using `shell.end` for an exhausted sequence.

| Literal prefix | Operation | Resource / access |
| --- | --- | --- |
| `git diff`, `status`, `show`, `log`, `ls-files`, `rev-parse` | `vcs.<verb>` | repository / read |
| `rg`, `grep`, `git grep` | `code.search` | code / read |
| `ls`, `rg --files` | `file.list` | file / read |
| `cat`, `nl`; `head`; `tail`; `wc` | `file.read`; `file.head`; `file.tail`; `file.count` | file / read |
| `sed -n` with a numeric line or line range followed by `p`, at most one file | `file.range` | file / read |
| `pwd`, `stat` | `file.inspect` | file / read |
| `cd`; `echo`; `jq` | `directory.change`; `shell.echo`; `data.query` | directory, shell or data / execute |
| `go test`, `npm test` | `test.execute` | code / execute |
| `gh pr create`, `view`, `diff`, `list` | `pull_request.<verb>` | pull_request / write for create, otherwise read |
| `safeoutputs`, `work-queue` | `safe_output.<operation>`, `work_queue.<operation>` | corresponding resource / read for help or queue read, otherwise execute |

The [shell projection](https://github.com/github/gh-aw/blob/main/pkg/uasdtw/shell.go) defines the exact verb allowlists and option exclusions, including Git external diff and output options and ripgrep preprocessors. A safe-output or queue call identifies an attempted operation, never a published effect. This classifier is not an authorization policy.

`leftUnknownOperations` and `rightUnknownOperations` count unclassified behavior observations once per tool start, not per constituent command or aligned pair. Omitted counts mean zero among selected observations. Unknown operations make that side `partial`. Even a zero distance does not establish command equivalence.

### Numeric projections

Prefer a single measured request stream per trace in this order: firewall token usage, context inference, `usage.report` from `usage`, `usage.report` from `agent`, subagent requests. Do not add overlapping sources or session aggregates. Retain tool durations separately. Values MUST be finite, nonnegative and at most `2^53-1`. Compare input, output, cache read and creation tokens, AI credits, request and tool milliseconds, and input/context window fraction only for explicitly inclusive input and a positive window. For `subagent.request`, map `cacheReadTokens` and `cacheWriteTokens` to `cacheReadInputTokens` and `cacheCreationInputTokens` respectively when the canonical field is absent. Preserve reported input units; unequal cache-inclusion flags are not interchangeable.

For each measured dimension use `r(x,y)=abs(x-y)/max(x,y)`, with `r(0,0)=0`. Compare per-step amount, cumulative amount and share of the branch's observed total (zero if total zero) by the mean of their three `r` values. Context fraction uses only per-step `r`. Local cost is the mean over the union of available dimensions. A one-sided dimension, incompatible input convention or request/tool mismatch costs one; disjoint trajectory dimensions are incompatible. Report observed subtotals apart from the last recorded root `session.result.totalCostUsd` and `durationMs`. These are not billing estimates. Sparse capture, duplicate receipts and different accounting conventions limit comparisons.

### Independent, shared and future alignment

`independent` MUST optimize each ordered channel separately with `sum-lengths-v1`. In `shared` (programmatic `full` only), optimize behavior once per branch. Join secondary evidence to unique anchors via parent event ID, tool call, turn or message ID in the same source scope. Conflicting links and multiple observations per anchor are unattributed; report their event indices. Only paired observations contribute; report incomplete coverage, never impute. `shared-mean-v1` divides accumulated cost by the number of scored pairs on this fixed path. This is not a second optimization. Outcomes remain direct.

A future multivariate profile could join vectors before optimization and minimize a weighted sum of local costs along one path. It would need a new version, frozen weights and dimensions, an explicit missing-component rule and validation against the independent baseline. It MUST NOT reuse the independent or shared profile identity.

## 4. Evidence and explanations

| Status | Meaning |
| --- | --- |
| `available` | Comparable observations, not a guarantee of complete capture. |
| `observed-empty` | Caller attests an empty population. Two empty populations have no distance. One empty versus nonempty is incompatible. |
| `missing` | No usable observation or completeness assertion, including absent files and header-only sessions. |
| `redacted` | Caller withheld evidence or selected fields contain only recognized mask markers. |
| `partial` | A subset is usable, for example after collection warnings, unknown classifications, truncation or incomplete links. Distances apply only to observed evidence. |
| `unsupported` | Caller knows the source cannot supply this projection. |
| `incompatible` | No admissible path, paired anchors or comparable dimensions. |
| `budget-exceeded` | Exact computation would exceed a limit. |

Preserve both side statuses. Redacted, unsupported and missing take precedence in that order. Only available or partial comparisons MAY have distances. Restrictions apply before projection. An observed-empty declaration conflicting with selected events is an error. No telemetry is **not** a measured zero, evidence of safety or perfect similarity. A caller SHOULD declare known coverage limitations; collectors cannot identify all forms of masking.

Recognize `***`, `***REDACTED***`, `[REDACTED]` and `<redacted>` on selected fields. Never use masked IDs as keys for shared alignment, completion matching or branch identity. A masked scope prevents correlation; a masked branch remains unmatched rather than being assigned to the root. An otherwise known security event or denial with masked identity stays visible and unmatched but MUST NOT be scored or cancelled against another mask. Preserve known denial counts but omit `additionalDenials` when a denial identity is withheld.

Consecutive nonzero local costs form a divergence region. Report its first labels, inclusive endpoint references and whether a zero-cost match follows. A horizontal or vertical step is not proof of an insertion, deletion or reorder. Length differences, adjacent equal observations and explicit retries are separate. Retry observations count `engine.retry`, tool starts marked `contextActionKind: retry`, and positive harness attempts beyond the first. A failed operation alone does not prove retry. These are observations across layers, not deduplicated incidents.

Every profile MUST independently compare security observations and non-allow network events as multisets, cancelling equal occurrences in source order. Emit unmatched references left then right, even on zero distance, unmatched branches or exhausted DTW budgets. The right excess of observed denial tuples is `additionalDenials` only when both sides have decision evidence or attest empty. It is not the net count; a new denied destination can replace another. A difference with incomplete baseline evidence is not proof of a new violation.

## 5. Results, privacy and compatibility

Emit [the generated result schema](https://github.com/github/gh-aw/blob/main/schemas/uas-dtw.schema.json) (`gh aw json-schema uas-dtw`), embedded as `dtw` in every [Audit JSON](https://github.com/github/gh-aw/blob/main/schemas/audit.schema.json) comparison. `schemaVersion: 1`, `algorithm: uas-dtw`, profile, profile version, strategy, optional radius, side summaries, root channels and evaluated cell count identify the comparison. Each channel records version, coverage and lengths; successful DTW adds raw cost, normalized distance, normalization and path length. Paths are opt-in arrays of `{left,right}` UAS indices. Branch references identify first events, not raw agent names.

Report static context by field name and `changed`, `left-only` or `right-only`, not values. Compare recorded engine, model policy, revision, runtime, skill and tool inventory, experiment assignments and explicitly supplied permissions/network metadata. Compare only opt-in v1 `sdiff` cross-run edit fingerprints, never run-local file IDs. Audit supplements this with comparable behavioral fingerprints, policy summaries and [AgBOM inventory](/gh-aw/specs/acs-agbom-implementation-specification/) projections. Unavailable context is not reconstructed from current repository settings.

`network.accessPolicy` compares the set of observed classifications when supplied, not request counts. It does not prove that a rule changed. Audit compares `networkPolicy` separately, including rule order, action, protocol, ACL and domains when both summaries contain rules. Manifest-only summaries can distinguish rule counts and SSL bump or DLP settings, but not same-size rule substitutions.

Audit MUST reject an explicit run identity mismatch. If workflow metadata lacks a run ID, compare the trace without attaching run-bound AgBOM inventory. This does not relax identity checks for standalone inventory export.

Implementations MUST respect source authorization, deletion and retention rules. Reports MUST NOT include commands, prompts, arguments, arbitrary tool output, native IDs, hosts, URLs, queries, headers, bodies, credentials or hashes of those payloads. References do not confer read access. These restrictions cover the DTW result, not pre-existing separately authorized Audit sections. Callers MUST NOT distribute a report outside the intersection of both inputs' permissions.

Identical inputs, versions, options and coverage MUST produce identical ordered arrays and numeric results. Go JSON encoding sorts map keys. No timestamps, random choices, external services, learned parameters or measured timings enter the result. Changes to selection, cost, tie order or normalization require new projection/profile versions. Breaking wire changes require a new schema version. Compare results only for matching definitions, constraints and coverage. No composite score is specified.

## 6. Limits and conformance

Distance uses one row, `O(min(n,m))` space. Alignment adds one byte per admissible cell and a linear path. Work is `O(n*m)` unrestricted or proportional to visited band cells plus sequence lengths. Default limits are 4,000,000 cells across channels and branches, and 32 MiB of array payload per alignment, reserving 16 bytes per row cell and possible output pair. Inputs, projection, allocator overhead and explanations are outside that workspace budget.

Audit bounds serialized input to 64 MiB per session. The adapter rejects more than 100,000 events or 100,000 embedded permission denials per side before alignment. These input limits fail the entire comparison rather than truncating security evidence. Batch callers MUST separately bound input sizes, number of pairs and retained reports. Cancellation MUST return an error. Never downgrade to an approximation.

Run `go test ./pkg/dtw ./pkg/uasdtw` with the [synthetic pair](https://github.com/github/gh-aw/tree/main/pkg/uasdtw/testdata). The full comparison MUST align behavior at `(2,2),(2,4)` with zero cost, report one extra retry, one extra denial and one extra guard block, model distance `1/2`, resource distance `1/6`, and no execution distance. The independent full-matrix oracle tests asymmetric costs, constraints and path reconstruction.

## 7. Research boundary

### ETHOGRAM v1

Amin et al. (§§3.1–3.3) serialize each call separately, omitting volatile IDs and timestamps, retaining selected arguments and truncating results to 50 characters. They embed each serialization with BGE-M3 or Cohere embed-v4. The local cost is `1 - cosine(u,v)` on those vectors. Their monotone DTW has no band or separate warp penalty and divides the minimum accumulated cost by the sum of episode lengths. Repeated identical polls can therefore align at zero additional cost.

The clustering unit is a single-goal episode, not necessarily a session. The authors cache segmentation boundaries and embeddings for reproducibility. Their HDBSCAN ensemble links pairs clustered together in at least 70% of runs and keeps connected components of at least three episodes. The separate ingestion gate uses mean-pooled cosine similarity, which ignores order. It flags candidates for reclustering, not confirmed drift (§§3.4–3.6).

Appendix B holds the embeddings and clustering procedure fixed. On Extended-Agent, exact optimal transport nearly matched DTW on tool-set contrast but scored 0.415 versus 0.499 on sequence contrast. Penalized edits were competitive on sequence contrast. On IT-Agent, an edit penalty of 0.3 improved raw tool-set contrast but left 23.6% of traces unclustered versus 15.3% for DTW. The paper does not establish that DTW always beats edit distance; matched-coverage evaluation across the full distance family remains open.

### UAS extensions and limitations

UAS DTW borrows **ordering, recurrence and normalization**, not the published encoder, segmentation, clustering or coverage gate. It compares supplied traces by branch with symbolic and numeric costs, optional constraints and separate security accounting. Evidence coverage here describes available observations, not the proportion of episodes assigned to clusters.

Audit's [local BM25 search](/gh-aw/reference/audit/#searching-session-evidence) retrieves evidence for a query within one session. Its scores depend on that session's term frequencies and document lengths. UAS DTW v1 MUST NOT rank, filter or deduplicate observations by search relevance before alignment.

The authors report weak discrimination in cross-project validation on a software-engineering agent with a small tool vocabulary. They suggest richer features such as sub-argument hashing. UAS v1 instead distinguishes known operations inside shell calls without publishing arguments or their hashes. This does not solve the general problem: two unrecognized commands can still compare alike. The paper's single-organization production results do not establish regression detection or drift efficacy for coding agents.

Appendix D also shows why evaluating symbolic projections only on tool-name overlap is circular. A future CAO evaluation should compare the same eligible episodes, report cluster count and largest-cluster size alongside noise, and check difficult pairs against independent behavioral judgments. A medoid describes what occurred, not what should occur.

## 8. Implementation and future consumers

Audit multi-run diffs always use the `full` profile and report divergence regions without listing the full alignment path. Go callers can select other profiles and request aligned event pairs with `uasdtw.Options{IncludePath: true}`.

See the [decision record](https://github.com/github/gh-aw/blob/main/docs/adr/uas-dtw.md) and [benchmark measurements](https://github.com/github/gh-aw/blob/main/pkg/uasdtw/README.md). Future logs and authorized CAO jobs could partition by workflow revision and coverage, compute bounded pair matrices, choose observed medoids and validate candidate clusters at matched coverage. Version catalogs separately, review novelty and mine candidate regressions outside DTW. Detectors should inspect denial and retry evidence directly. Experiments should compare treatment and control within task strata, reporting independent channels and excluded pairs. Graders require separate thresholds and reference provenance.

## 9. References

- Harsh Amin et al. (2026), [ETHOGRAM: Clustering Tool-Use Traces by Executable Behavior](https://arxiv.org/abs/2612.35583v1), arXiv preprint, [paper](https://arxiv.org/pdf/2612.35583v1).
- Jianlv Chen et al. (2024), [M3-Embedding: Multi-Linguality, Multi-Functionality, Multi-Granularity Text Embeddings Through Self-Knowledge Distillation](https://arxiv.org/abs/2402.03216), per-call encoder used in ETHOGRAM.
- Hiroaki Sakoe and Seibi Chiba (1978), [Dynamic programming algorithm optimization for spoken word recognition](https://doi.org/10.1109/TASSP.1978.1163055), IEEE TASSP 26(1), 43–49.
- Meinard Müller (2007), [Dynamic Time Warping](https://doi.org/10.1007/978-3-540-74048-3_4), Information Retrieval for Music and Motion, chapter 4.
- Mohammad Shokoohi-Yekta et al. (2017), [Generalizing DTW to the multi-dimensional case requires an adaptive approach](https://doi.org/10.1007/s10618-016-0455-0), Data Mining and Knowledge Discovery 31, 1–31.
- Ricardo J. G. B. Campello, Davoud Moulavi and Jörg Sander (2013), [Density-Based Clustering Based on Hierarchical Density Estimates](https://doi.org/10.1007/978-3-642-37456-2_14), PAKDD.
- Gabriel Ilharco et al. (2019), [General Evaluation for Instruction Conditioned Navigation using Dynamic Time Warping](https://arxiv.org/abs/1907.05446), reference-length exponential normalization, not `sum-lengths-v1`.
