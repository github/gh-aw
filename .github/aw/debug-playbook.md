---
description: Diagnose gh-aw codes without dispatch.
disable-model-invocation: true
---

# Debug Playbook

Fix first failing boundary; [debugging gates](debug-agentic-workflow.md).
Do not dispatch workflows/execute artifacts; keep secrets/prompts/config/reasoning private.

## Start here

Preserve `RUN_URL`, including its fragment; derive `REPO` (`HOST/OWNER/REPO`)/`RUN_ID`. Qualify bare IDs.

```bash
: "${RUN_URL:?Set URL}"
: "${REPO:?Set HOST/owner/repo}" "${RUN_ID:?Set ID}"
EVIDENCE="${TMPDIR:-/tmp}/gh-aw-debug-evidence"
gh aw audit "$RUN_URL" --no-baseline --timeout 2m \
  --output "$EVIDENCE" --json
```

Check report completeness, `overview`, `key_findings`, `recommendations`, and `errors`.
Timeout: incomplete JSON report; fetch missing evidence.
Read only the linked `playbook_url`/code row; [cluster fleets](analyzing-runs.md).
Keep code/severity; advisory/pending/skipped/policy-denied may be intentional.
[Unmapped codes](#unmapped-codes).

## Audit findings

| Codes|Check|Remedy|
| ---|---|---|
| `workflow_failed`|First error.|Fix cause, not conclusion.|
| `workflow_timeout`|Step/budget/result.|Unblock/narrow; justify timeout changes.|
| `multiple_errors`|Cause vs cascades.|Fix cause.|
| `mcp_server_failures`, `tools_not_available`|MCP setup/availability.|Fix tool/server/config/auth; retain permission scope.|
| `tool_error`|Call result.|Fix tool/config/auth; retain permission scope.|
| `model_unavailable`, `model_endpoint_unsupported`|Full same-run inventory: absent model/incompatible API.|[Model availability](#model-availability); verify candidate/API, edit pin, recompile.|
| `model_availability_unknown`|Missing/incomplete/invalid/ambiguous/contradictory reflection.|Inspect discovery/auth; do not declare removal/switch models without evidence.|
| `no_eligible_model_candidate`|Startup model resolution; engine, policy, endpoint and effort constraints.|Review `models.allowed`/`models.blocked` or engine and effort constraints.|
| `model_resolution_failed`|Failed `model.resolution`; missing same-role startup-stop evidence.|Advisory: verify pins; unproven cause.|
| `subagent_model_not_observed`|Spawn, child usage, evidence.|Missing observations != nonexecution.|
| `subagent_model_unavailable`|Child model/request/provider policy/catalog.|Verify child separately; [model/engine guide](debug-model-engine-misconfiguration.md).|
| `subagent_failed`|Child error; parent dispatch.|Fix child cause; parent success != child success.|
| `blocked_network_requests`|Destination, caller, denial, necessity.|Fix URL/tool or authorize narrow destination; retain firewall.|
| `threat_detection_job_failed`, `engine_step_failed`|Detector/evals error/execution state.|Fix engine/proxy startup; failed/green job != clean verdict/evals.|
| `threat_detected`|Private structured verdict/artifact.|Stop unsafe effects; inspect only redacted verdict evidence. Never publish payloads.|
| `safeoutputs_command_blocked`|Claude denied Bash `safeoutputs`.|Add `safeoutputs *` to `tools.bash`; recompile.|
| `high_token_usage`, `many_iterations`|Tokens/cache/turns, repeated calls.|[Optimize](optimize-agentic-workflow.md) scope/context/loops before raising caps.|
| `agentic_resource_heavy_for_domain`, `agentic_overkill_for_agentic`|Assessment, deterministic alternatives.|Script mechanical work; retain necessary judgment.|
| `agentic_poor_agentic_control`, `agentic_partially_reducible`|Stop rules, tools, reducible stages.|Bound loops; extract deterministic work; preserve outcomes.|
| `agentic_model_downgrade_available`|Capability/API needs; measured alternatives.|Benchmark; no auto-downgrade.|
| `agentic_delegated_context_present`|Delegation/context.|Deduplicate; advisory, not always error.|
| `workflow_succeeded`|Downstream effect.|Verify effect; conclusion alone insufficient.|

<!-- instruction-prefix-end -->

## Agent, model, and proxy classifications

Inspect `agent-stdio.log`/`agent_execution.json`/errors/reflection/proxy/[inventory](#model-availability).
Prose != native error.

| Codes|Check|Remedy|
| ---|---|---|
| `inference_access_error`, `inference_access_denied`, `authentication_failed`|Native 401/403, credential names, permissions/policy/guards.|Fix access/config; budget/policy denial != credential rotation.|
| `copilot_authentication_failed`|Terminal Copilot inference HTTP 401; see credential checks below.|Check and repair the configured credential.|
| `copilot_models_authentication_failed`|Copilot GET `/models` HTTP 401 before execution; see credential checks below.|Check and repair the configured credential.|
| `mcp_policy_error`|Blocked MCP server; organization policy.|Use approved tool/authorized policy correction; no bypass.|
| `model_not_supported_error`, `model_endpoint_mismatch_error`, `model_endpoint_mismatch`|Model, API, tool protocol, same-run inventory/routes.|Follow [model/engine guide](debug-model-engine-misconfiguration.md); endpoint change != availability.|
| `http_400_response_error`|Provider diagnostic, endpoint, feature/schema.|Fix unsupported request; 400 alone != model removal.|
| `unsupported_endpoint`, `invalid_selection`, `uncorroborated_endpoint`, `uncorroborated_selection`, `harness_selection_mismatch`, `provider_mismatch`|Selection vs harness model/API/metadata.|Align selection/API; never invent evidence.|
| `unsupported_effort`|Effort vs engine/model support.|Use supported effort/mapping; no silent discard.|
| `missing_model_pricing_error`, `unknown_model_ai_credits`|Proxy pricing/`missing_model_pricing_model_name`.|Fix pricing/version/config; retain accounting.|
| `invocation_cap_exceeded`, `max_runs_exceeded`|Used/max pooled inference calls.|Narrow work; exhausted run cannot recover via identical retries.|
| `max_ai_credits_exceeded`, `ai_credits_rate_limit_error`, `ai_credits_limit_exceeded`|Used/max credits; cap.|Stop; reduce work or authorize future budget.|
| `max_cache_misses_exceeded`|Miss counters; prompt/cache changes.|Stabilize context/cache; no exhausted-guard retry.|
| `effective_tokens_limit_exceeded`|Effective tokens; prompt/turn growth.|Reduce context/iterations; retain guard.|
| `permission_denied_limit_exceeded`|Denied calls; allowed tools.|Stop denied calls; use allowed tools; don't raise budget.|
| `model_policy_violation`, `content_filter`|Provider/proxy reason; endpoint mismatch separately.|Correct request within policy; no credential swap/bypass.|
| `awf_api_proxy_blocking_requests`|Specific budget/policy/filter guard.|Address guard; blocking alone != authentication failure.|
| `capi_quota_exceeded_error`|Native 429; exhausted retries.|Respect quota/reset; no retry storm.|
| `rate_limit_wait_exceeded`, `rate_limit_error`|429/provider, `Retry-After`, retries, `max-delay-ms`, timeout.|All harnesses/BYOK: retry only 429/transient, never after safe outputs. Respect both bounds and terminal quota/proxy guards; no unauthorized redispatch.|
| `capi_server_error`, `engine_outage`, `infrastructure_error`|Exhausted native 5xx/infrastructure timeline.|Report cause; bounded backoff, no unapproved redispatch.|
| `agentic_engine_timeout`|Step/SDK budget vs post-result `watchdogFired=true`.|Fix genuine stall; post-result watchdog alone != timeout.|
| `sandbox_runtime_crash`|Exit/signal, resources, runtime revision.|Fix crash/resources; retain redacted diagnostic/version.|
| `goal_already_active`|Unfinished goal.|Update/complete existing goal; no duplicate.|
| `shell_expansion_guard_rejected`|Private denied command; allowed syntax.|Use allowed tools; no dangerous expansion/obfuscation/bypass.|
| `ERR_MODEL_PIN_REFLECT_REQUIRED`|Missing `--reflect`.|Supply same-run reflection.|

For Copilot 401s, check `agent-stdio.log`, sanitized session evidence and the
upstream error artifact. Rejection does not prove expiry. Check the configured
credential source (`COPILOT_GITHUB_TOKEN` by default) for expiry or revocation;
replace or reauthorize it. Don't change the prompt or `model: auto`, or retry
unchanged credentials.

## Model availability

Read `engine_config` ([start](#start-here)). Pi `not advertised`:
confirmed absence → `model_unavailable`; incomplete/invalid/ambiguous evidence →
`model_availability_unknown`. No auto-substitution.
Missing job/step evidence:
`gh run view "$RUN_ID" --repo "$REPO" --log`.

### Inspect cached models

```bash
gh aw models --json --refresh-observed=false --logs-dir "$EVIDENCE"
gh aw models --repo "$REPO" --logs-dir "$EVIDENCE" --refresh-count 5
```

`catalog`/`aliases`/`observed` differ; aggregates != same-run access.

### Verify exact same-run inventory

Read same-run `$EVIDENCE/run-$RUN_ID/sandbox/firewall/awf-reflect.json` (or audit path).

```bash
: "${MODEL:?Set exact model}" "${PROVIDER:?Set provider}"
jq --arg model "$MODEL" --arg provider "$PROVIDER" '
  {models_fetch_complete, endpoints: [
    .endpoints[]?
    | select(.configured == true and .provider == $provider)
    | {provider, models,
       routing: [.routing_models[]? | select(.model_id == $model)]}
  ]}' "$EVIDENCE/run-$RUN_ID/sandbox/firewall/awf-reflect.json"
```

Resolve `model_aliases` per harness; keep version IDs, strip prefix/query. `routing_models` != inventory.

| Evidence|Meaning|
| ---|---|
| Complete discovery; one matching configured endpoint; valid array; exact ID absent|Unavailable; inspect candidate endpoints.|
| Missing/incomplete/malformed/contradictory reflection; ambiguous/wrong endpoint; null inventory|Availability is unknown; inspect discovery/auth.|
| ID present; API absent from `supported_endpoints`|Endpoint mismatch. Follow [model/engine guide](debug-model-engine-misconfiguration.md).|
| ID present; inference rejected|Inspect request model/API/status/policy/auth error.|

`token-usage.jsonl`: empty file + fatal startup rejection supports no inference;
missing file: unknown. If audit fails, try `gh run download` for `agent`/`info`.

### Compare one success

```bash
: "${BASE_RUN_ID:?Set successful ID}"
gh aw audit "$BASE_RUN_ID" "$RUN_ID" --repo "$REPO" \
  --output "$EVIDENCE" --json
```

Compare with the first run: model/provider, credential source (names only),
revision/runtimes/inventory. Differences at the same AWF version are not proof
of regression or retirement.
Find pins with `git log -S 'model: PROVIDER/MODEL' -- WORKFLOW.md`.
Verify provider/API/capabilities/policy before editing; recompilation != inference.

## Completion and safe-output errors

Trace registration through publication.
Nonempty `safeoutputs.jsonl` != publication.

| Codes|Check|Remedy|
| ---|---|---|
| `agent_startup_failure`|First setup/engine error.|Fix startup; missing output != agent choice.|
| `engine_driver_failure`, `driver_crash`|Driver exit/signal; final native error.|Fix driver first; nonzero exit alone != outage.|
| `secret_redaction_failure`|Redaction status; sanitized diagnostic.|Repair redaction before publication; never expose raw logs/disable masking.|
| `safeoutputs_cli_error`|Arguments, registration, denial.|Fix supported invocation/allowlist; no unauthorized `gh` writes.|
| `invalid_safe_outputs`|Record errors; generated schema.|Fix emitted type/fields; retain validation.|
| `safe_output_dependency_invalid`, `safe_output_dependency_failed`|Graph IDs/aliases/edges/cycles/results.|Fix graph/prerequisites; queued/staged/delegated != published. Never replay mutations.|
| `missing_terminal_safe_output`|Expected terminal tool, denied calls, last session event.|Fix publication/prompt completion contract; silence is not an intentional noop.|
| `request_rejection`, `prompt_exhaustion`, `unknown`|Native error/budget/evidence.|Resolve cause; unevidenced stays unknown.|
| `output_token_exhaustion`|Final main call: output tokens, finish reason, empty text/no tool call.|Lower effort; split large writes into smaller tool calls; use a larger output limit.|
| `ERR_VALIDATION`, `E001`|Fields/types, target IDs, schema.|Fix producer; no silent coercion.|
| `E002`, `MAX_COUNT_REACHED`, `connector_budget_exceeded`|Cap vs attempts/records.|Reduce count; no replay.|
| `E003`|Named count/size limit.|Split/reduce authorized payload.|
| `ERR_PERMISSION`, `E004`, `APPROVE_WORKFLOW_RUN_PERMISSION_DENIED`, `DISCUSSIONS_TOKEN_SCOPE_MISMATCH`|Target/scope, permissions, token type.|Fix authorized permissions; never expose tokens/evade guards.|
| `E006`|Body/string length.|Shorten; retain required content.|
| `E008`|URL count/limit.|Reduce links; no concealment.|
| `ERR_API`, `E007`|GitHub status; operation guard.|Resolve API/target cause; policy skip != failed mutation.|
| `ERR_CONFIG`, `ERR_ADMISSION`, `ERR_TOKEN_BROKER_AUTHENTICATION`|Schema/OIDC/auth/admission.|Fix config/auth; honor denials/outage policy; recompile; keep credentials/environment private.|
| `ERR_COMPILED_WORKFLOW_PROVENANCE_REQUIRED`, `ERR_COMPILE_AGENTIC_VERSION_BLOCKED`, `ERR_COMPILE_AGENTIC_VERSION_OUTDATED`|Version/provenance/minimums/blocklist.|Update gh-aw; recompile/publish source+lock; retain enforcement.|
| `ERR_GRADER_SESSION_INVALID`|Unified event array: type/data/provenance.|Fix producer/caller; never fabricate sessions.|
| `ERR_SAFE_OUTPUT_TOOL_COPY_FAILED`|Tool deep-copy failure.|Fix definition/loader; retain copy isolation.|
| `ERR_SAFE_OUTPUTS_GATEWAY_CONFIG`|Numeric `MCP_GATEWAY_PORT`; private `MCP_GATEWAY_AGENT_ID` present.|Fix config; retain readiness/auth.|
| `ERR_NOT_FOUND`, `TARGET_NOT_FOUND`|Target/repository/visibility.|Correct target/access; 404 may hide resources.|
| `ERR_PARSE`|JSON/NDJSON framing/schema/producer.|Fix producer/format; retain private evidence.|
| `ERR_SYSTEM`, `E099`|First file/git/process failure.|Fix I/O/runtime/checkout; wrapper is not cause.|
| `no_new_commits`, `missing_pr_head`, `shallow_history`|Commits/refs/history.|Verify no-op; prepare PR refs/full history before agent.|
| `signed_commit_publication_indeterminate`|Remote tip.|Check read-only; no retry if unknown.|
| `E009`, `CONFIG_HASH_MISMATCH`|Source vs lock hash.|Recompile/publish source+lock together; no manual hash edit.|
| `E010`, `RATE_LIMIT_EXCEEDED`|Retry budget; reset headers.|Stop exhausted retries; respect reset/backoff; reduce API work.|
| `POLICY_FILE_PROTECTION_DENIED`, `contract_file_protection`|Patch paths vs allowed/protected files.|Respect intentional skip; constrain change, retain protection.|
| `contract_patch_size`, `contract_patch_files`|Size/file caps.|Shrink patch.|
| `patch_too_large`|Git buffer (ENOBUFS).|Shrink incremental patch.|
| `contract_empty_patch`|No changes with `if-no-changes: error`.|Check the base diff; use the no-op path if appropriate.|
| `contract_target_repo`, `contract_target_branch`|Repo/base vs target and stacking rules.|Use an authorized target.|
| `stale_review_snapshot`|Live PR state/head/base vs snapshot.|Review the current diff, not the stale draft.|
| `NO_CONTEXT`|Trigger context; explicit target.|Supply authorized target/context-appropriate output.|
| `NO_LABELS_PROVIDED`|Requested/existing labels.|Supply valid labels; don't claim mutation.|
| `REQUIRED_LABELS_MISMATCH`, `REQUIRED_TITLE_PREFIX_MISMATCH`|Labels/title vs guards.|Respect deliberate skip; fix mistaken target/config only.|
| `TARGET_LOCKED`, `NOT_AWAITING_APPROVAL`|Lock/approval state.|Respect state; no unrelated unlock/approval.|
| `STALE_WORKFLOW_RUN_HEAD`|Run head SHA vs the PR's current head.|Approve a run for the current head; never approve a stale run.|
| `DAILY_AIC_QUOTA_STOP`, `quota_reserve`, `quota_exhausted`, `rate_limited`|Quota/retry-not-before.|Stop/defer within bounds; missing accounting != zero.|
| `AIC_USAGE_UNKNOWN`, `AIC_USAGE_UNPRICED`|Missing/unpriced usage.|Fix access/pricing; budget unknown.|
| `permission_denied`|Business response; operation authority.|Fix authorized credentials/permissions, not quota.|

| `skipped_staged`|Staging.|No authorization/mutation.|
| `not_configured`|Requirement.|Correct omission; recompile.|
| `allowed`, `completed`|Decision/request.|Verify freshness/effect; not publication.|
| `authority_unavailable`|Authority/OIDC transport/status.|Fix access/service; fail-closed.|
| `invalid_preparation`|Caller/inputs/binding.|Fix preparation; never fabricate/mutate.|
| `invalid_validity`|Expiry/clock/budget.|Block expiry.|
| `evidence_failed`|Trusted storage/durability/platform.|Repair before execution; fail-closed.|
| `post_effect_evidence_failed`|Effect/evidence.|Reconcile read-only; never replay.|
| `target_selector_invalid`|Selector/scope.|Correct authorized target.|
| `deferred_executor`|Executor boundary.|Verify authorization; deferral != approval/publication.|

## Merge guard codes

Check current PR head/base/checks/reviews/guards; diagnosis isn't merge authorization.

| Codes|Check|Remedy|
| ---|---|---|
| `source_branch_invalid`, `target_base_branch_invalid`, `branch_not_allowed`, `base_branch_not_allowed`|Head/base patterns.|Fix authorized config.|
| `target_branch_protected`, `target_branch_default`, `target_branch_has_no_open_pr`|Protection/default/PR.|Retain branch/PR restrictions.|
| `pr_is_draft`, `pr_not_open`|Draft/open.|Honor readiness; stop closed/merged PRs.|
| `merge_conflicts`, `not_mergeable`|Unknown != conflict.|Resolve reviewed-head conflicts; bound waits.|
| `missing_required_labels`, `title_prefix_mismatch`|Labels/title.|Correct authorized metadata; retain guards.|
| `required_checks_missing`, `required_checks_failing`, `required_check_producer_missing`, `required_check_producer_mismatch`, `required_check_producer_ambiguous`|Identity/SHA/completion/result/app IDs.|Require complete/unambiguous current-head configured-producer checks; no bypass.|
| `pending_reviewers`, `blocking_review_state`, `blocking_individual_review`, `unresolved_review_threads`, `required_approval_missing`|Vetoes/threads; current-head allowlisted human approval.|Address feedback; retain reviewer independence.|
| `protected_files_modified`|All live PR files: deletions/both rename sides; shared rules/exclusions.|Independent manual review/merge or trusted authorized scoped exclusions + recompile. `protected-files: allowed` disables only this gate, not caution/other guards.|
| `manual_review_caution`|PR/review/protected-files/caution.|Independent manual review/merge; approvals/dismissals/labels/green checks cannot clear guard.|
| `merge_not_completed`, `merge_operation_error`, `merge_outcome_indeterminate`|Live merge state.|Reconcile read-only; no retry if unknown.|

## Parser and ledger diagnostics

| Codes|Check|Remedy|
| ---|---|---|
| `malformed_jsonl`, `malformed_agy_event`, `malformed_message_content`|Framing/event shape; truncation.|Fix compatibility; partial evidence != zero activity.|
| `malformed_tool_request`, `malformed_tool_response`, `partial_tool_capture`|Call/result IDs; capture boundaries.|Fix capture; missing counterpart stays unknown.|
| `invalid_usage`, `invalid_source_metadata`|Usage; source attribution.|Fix producer; never invent tokens/model attribution.|
| `invalid-json`, `invalid-envelope`, `invalid-schema`, `unsupported-version`|Ledger framing/envelope/schema/version.|Fix compatible producer; retain bad records/history.|
| `invalid-sha`, `missing-parent`, `cycle`, `truncated-record`|Digest, parents, DAG, newline.|Fix authorized producer/storage; never fabricate hashes/history.|

## Work-queue codes

Read-only: [queue playbook](work-queue.md).
Check repo/branch/tip, request ID, Work/Claim/dispatch IDs, run binding, receipts.
Never rewrite history, fabricate commits, reuse request IDs for different intent,
or bypass profiles/effect scope.

| Codes|Check|Remedy|
| ---|---|---|
| `unsupported_protocol`|Policy vs ledger versions.|Recompile stale policy. Only for confirmed [older ledgers](../../docs/src/content/docs/reference/work-queue.md#older-ledgers): pause all writers, drain runs before reset.|
| `codec_invalid`, `invalid_json`, `invalid_utf8`, `invalid_unicode`, `duplicate_key`, `noncanonical_number`|Canonical bytes/keys/Unicode/numbers.|Fix producer input; never edit history.|
| `ledger_invalid`, `checkpoint_invalid`, `ledger_limit`|Commit chain, checkpoint position, 64 MiB cap.|Stop publication; `compact` for size; restore from Git ancestry.|
| `queue_missing`, `policy_missing`, `policy_invalid`, `pool_invalid`|Branch exists; compiled `GH_AW_WORK_QUEUE_POLICY`; pool in `aw.json`.|First producer submit creates branch; fix `aw.json`, recompile.|
| `repository_unavailable`, `repository_scope_invalid`, `branch_invalid`, `git_transport_failed`|Repo/branch, credentials, Git failure.|Restore transport; reread tip.|
| `actor_unauthorized`, `unauthorized_operation`, `resource_unauthorized`|Actor repo, role vs operation, effect scope.|Use the role that owns the operation.|
| `cas_exhausted`, `publication_conflict`, `publication_invalid`|8 CAS attempts lost to writers.|Rerun; reread first, publication may have committed.|
| `request_invalid`, `request_reused`, `reason_invalid`, `usage`|Kind/params/ops, request ID, reason enum, argv, stdin shape.|Fix argv/request; same intent retries are idempotent.|
| `graph_invalid`, `work_identity_invalid`, `work_invalid`, `resource_invalid`|Graph/node identity, Work fields, resource refs.|Fix submission; keep admitted identity.|
| `dependency_cycle`, `dependency_invalid`, `dependency_pending`, `observation_invalid`|DAG edges, predecessor state, Observation fields.|Fix graph; never fabricate completion.|
| `resource_limit`, `assignment_limit`, `work_queue_pending_limit`, `work_queue_graph_limit`, `work_queue_intent_limit`, `work_queue_collection_limit`|Nodes, pending, 48 KiB assignment, 4 MiB intents.|Drain, split, batch.|
| `work_queue_intent_invalid`, `finish_intents_invalid`|Calls/finish records.|Fix producer; no replay.|
| `snapshot_invalid`|Size/schema/origin/role.|Recapture at activation.|
| `dispatcher_invalid`|`GH_AW_WORK_QUEUE_DISPATCHER` JSON: pool, parallel, retry, frequency.|Fix and recompile.|
| `schedule_invalid`|`GH_AW_WORKFLOW_ID`, `GH_AW_WORK_QUEUE_SCHEDULE_POOL`.|Recompile worker.|
| `backoff_invalid`|`GH_AW_WORK_QUEUE_BACKOFF`.|Fix producer schedule; recompile.|
| `work_queue_dispatch_budget_exceeded`|Requested vs remaining run budget.|Lower `max_dispatches` or adjust safe-output cap.|
| `work_queue_profile_not_approved`|Pool profile.|Set `tools.work-queue.worker: true`; recompile.|
| `work_queue_worker_not_allowlisted`|Dispatcher `dispatch-workflow`.|Allowlist worker; recompile. Others never claimed/launched.|
| `continuation_destination_invalid`|Parent worker/pool.|Restore approved routing.|
| `work_queue_worker_dispatch_unsupported`|Role.|`dispatch_next` is dispatcher-only.|
| `work_queue_worker_submit_disabled`|`tools.work-queue.allow-submit`.|Stop child submissions.|
| `work_queue_control_claim_not_authorized`|Run binding.|Submit only under bound open Claim.|
| `external_admission_unverified`|Dependency/subject/Issue ID.|Verify reference and read access.|
| `ownership_conflict`, `claim_conflict`, `claim_missing`, `work_missing`, `work_terminal`|Work state/owner, Claim ID reuse.|Release before cancel; respect terminal Work.|
| `ERR_WORK_QUEUE_CLAIM_SCOPE`, `claim_scope_invalid`, `claim_ineffective`, `work_queue_claim_handle_required`|Claim open, handle, dispatch bound to this run+attempt.|Use original `claim_handle`; no effects after Claim closes.|
| `dispatch_missing`, `dispatch_state_conflict`, `run_binding_conflict`, `work_queue_assignment_unknown`|Dispatch state; bound workflow/run/attempt.|Rerun only the bound run; else `release`.|
| `work_queue_effect_scope_denied` (E004)|Target repo vs profile `effect_scope`.|Target the worker's repository.|
| `issue_binding_conflict`, `issue_binding_invalid`|Issue ID/closure.|Use only this Work's bound Issue and valid close event.|
| `tracker_binding_conflict`|Tracker link.|Keep original tracker exclusive to Work.|
| `approval_required`|Issue approval.|Wait before claiming.|
| `continuation_receipt_missing`|Request.|Supply accepted receipt.|
| `continuation_receipt_invalid`|Schema/IDs/status.|Fix producer.|
| `continuation_receipt_mismatch`|Claim/digest/route/depth.|Match original request.|
| `continuation_evidence_invalid`|Run ID, attempt, output digest.|Restore matching evidence; never fabricate.|
| `continuation_authorizer_unavailable`|Node, admission script/result.|Restore authorizer; never bypass.|
| `continuation_authorization_scope_changed`|Successor vs admission.|Stay within authorized scope.|
| `continuation_writes_prohibited`|Work effect scope.|Use a permitted route; no approval Issue for prohibited writes.|
| `continuation_config_invalid`|Route, max depth (1-16).|Queue: `workqueue` or `issue`; otherwise `dispatch` with compiled local `workflow_file`.|
| `continuation_route_failed`|Route error/code.|Reconcile effects; fix cause before retry.|
| `continuation_dispatch_rejected`|Dispatch response.|Correct workflow/ref before retrying.|
| `continuation_dispatch_outcome_unknown`|Response/matching run.|Verify acceptance before any retry; no automatic resend.|
| `continuation_inbound_invalid`|Payload schema.|Fix input; not routed.|
| `projection_rate_pending`|Rate limit.|Keep pending for terminal failure evaluation; recheck after reset.|

## Unmapped codes

| Codes or signature|Check|Remedy|
| ---|---|---|
| HTTP `401`, `403`, `404`, `429`, `5xx`|Operation, response, proxy guard, policy.|Distinguish auth/SSO, hidden resource, quota, outage; status alone insufficient.|
| JSON-RPC `-32700`, `-32600`, `-32601`, `-32602`, `-32603`, `isError`|Protocol vs tool failure.|Fix parse/request/method/params/client/schema/server.|
| `EACCES`, `ENOENT`, `ETIMEDOUT`, process exit/signal|Operation/path; fatal vs caught.|Fix boundary; caught `/run/awf-config-audit` warning doesn't prove later inference failure.|
| `ECANCELED`|Queue Git command cancelled on `SIGINT` or `SIGTERM`.|Check why the run stopped; retry if cancellation was unintended.|
| Unlisted code, compile/schema/scanner error|Identifier/revision/emitter/caller.|Trace cause; add regression/row; report gaps, never guess.|

No run: [compile-only gates](debug-compilation.md); inspect file/line.
Compilation != execution authority.

Report code/revision/evidence/uncertainty/remedy/execution.
No blind retries/downgrades/credential-rotation/guard-bypass.
