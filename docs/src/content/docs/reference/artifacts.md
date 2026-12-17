---
title: Artifacts
description: Complete reference for artifact names, directory structures, and download patterns used by GitHub Agentic Workflows.
sidebar:
  order: 298
---

GitHub Agentic Workflows upload several artifacts during workflow execution. This reference documents every artifact name, its contents, and how to access the data — especially for downstream workflows that use `gh run download` directly instead of `gh aw logs`.

The `agent` and `agent-output-fallback` uploads require successful built-in secret redaction and every configured custom secret-masking step, regardless of whether the agent firewall is enabled. Failed, skipped, cancelled, or missing redaction steps block both uploads, including custom steps with `continue-on-error: true`. An engine failure alone does not block these uploads when redaction succeeds.

## Cross-run artifact trust

The built-in safe-output handoff consumes current-run structured outputs through configured handlers. A custom privileged `workflow_run` consumer downloading another run's artifacts crosses a separate trust boundary. Matching the repository ID, workflow name, branch, or successful conclusion does not prove that the producer ran trusted code: a base-repository workflow can process a fork PR. Redaction removes matching secrets; it does not authenticate artifact content or make it executable code.

For downstream consumers:

- Validate the intended producer repository, workflow, event, run ID, and immutable source SHA against the consumer's trust policy. A producer-supplied manifest alone is not independent evidence of provenance.
- Download to an isolated staging directory, not over the checkout or a directory containing scripts/configuration used by subsequent steps. Reject unexpected paths, traversal, links, and files outside the expected layout.
- Parse only expected data formats with schema, size, and value limits. Do not source scripts, run binaries, import modules, or execute package-install/build hooks from an untrusted artifact.
- Keep credentials and write permissions out of jobs that must execute untrusted output. Pass only validated data into a separate narrowly scoped privileged operation.

Artifact names and checksums identify selected content, not whether that content is trustworthy. These checks are consumer responsibilities; generic download-and-execute steps are not made safe by compiling the surrounding workflow.

## Quick Reference

| Artifact Name | Constant | Type | Description |
|---------------|----------|------|-------------|
| `agent` | `constants.AgentArtifactName`<br/>Source: `pkg/constants/job_constants.go` | Multi-file | Unified agent job outputs (logs, safe outputs, token usage summary) |
| `agent-output-fallback` | `constants.AgentOutputFallbackArtifactName` | Multi-file | Small dedicated copy of processed agent output, raw safe-output NDJSON, execution evidence, token usage, and model-routing records, used when the larger `agent` upload fails or times out |
| `activation` | `constants.ActivationArtifactName` | Multi-file | Activation job output (`aw_info.json`, `prompt.txt`, rate limits) |
| `firewall-audit-logs` | `constants.FirewallAuditArtifactName`<br/>Source: `pkg/constants/constants.go` | Multi-file | AWF firewall audit/observability logs (token usage, network policy, audit trail) |
| `detection` | `constants.DetectionArtifactName` | Conditional | Bundled JavaScript detector: structured verdict, execution evidence, usage records, and firewall logs; `detection.log` is intentionally **not** uploaded (see below) |
| `safe-output` | `constants.SafeOutputArtifactName` | Legacy/back-compat | Historical standalone safe output artifact (`safe_output.jsonl`); in current compiled workflows this content is included in the unified `agent` artifact instead |
| `agent-output` | `constants.AgentOutputArtifactName` | Legacy/back-compat | Historical standalone agent output artifact (`agent_output.json`); in current compiled workflows this content is included in the unified `agent` artifact instead |
| `info` | `constants.InfoArtifactName` | Single-file | Standalone copy of the workflow run information (`aw_info.json`), uploaded by the activation job in addition to the copy bundled in the `activation` artifact |
| `aw-info` | — | Legacy/back-compat | Historical standalone engine-configuration artifact (`aw_info.json`); current compiled workflows upload this as `info` instead |
| `prompt` | — | Legacy/back-compat | Historical standalone prompt artifact (`prompt.txt`); in current compiled workflows `prompt.txt` is included in the `activation` artifact instead |
| `experiment` | `constants.ExperimentArtifactName` | Multi-file | A/B experiment state (`state.json`) uploaded by the activation job when experiments are declared in the frontmatter |
| `usage` | `constants.UsageArtifactName` | Multi-file | Compact conclusion-job artifact with workflow-run metadata and token-usage files used by lightweight reporting and forecasting paths |
| `uas.jsonl` | `constants.UnifiedSessionArtifactName` | Unarchived | Redacted unified agentic session, available as a direct download from the workflow run |
| `graders` | `constants.GradersArtifactName` | Conditional | Combined built-in and custom JavaScript results and data-only manifest from the separate `graders` job |
| `evals` | `constants.EvalsArtifactName` | Single-file | BinEval evaluation results (`evals.jsonl`) uploaded by the evals job when `evals` are declared in the workflow frontmatter |
| `safe-outputs-items` | `constants.SafeOutputItemsArtifactName` | Multi-file | Safe output items manifest (`safe-output-items.jsonl`), temporary ID map (`temporary-id-map.json`), and failure diagnostics (`safe-output-errors.json`, written only when the `Process Safe Outputs` step fails) |
| `code-scanning-sarif` | `constants.SarifArtifactName` | Single-file | SARIF file for code scanning results |

> [!IMPORTANT]
> Sync note: This table mirrors artifact-name constants in `pkg/constants/job_constants.go` and `pkg/constants/constants.go`. When those constant values change, update this page and the downstream artifact references in `docs/src/content/docs/reference/audit.md` and `docs/src/content/docs/reference/cost-management.md`.

## Legacy artifact names

:::caution[Deprecated]
`safe-output` and `agent-output` became legacy in the gh-aw `v0.34.x` unified-agent-artifact rollout. New downstream consumers should migrate to the unified `agent` artifact now; `gh aw logs` and `gh aw audit` keep reading the legacy names only for back-compat with older runs. Removal is planned no earlier than gh-aw `v1.0`.
:::

## Artifact Sets

The `gh aw logs` and `gh aw audit` commands support `--artifacts` to download only specific artifact groups. `logs` defaults to `usage`; `audit` defaults to `all`.

| Set Name | Artifacts Downloaded | Use Case |
|----------|---------------------|----------|
| `all` | All ZIP artifacts | Full analysis |
| `agent` | `agent`, `agent-output-fallback` | Agent logs and outputs |
| `activation` | `activation` | Activation data (`aw_info.json`, `prompt.txt`) |
| `info` | `info` | Compact workflow-run information (`aw_info.json`) |
| `firewall` | `agent` | Network policy and firewall audit data |
| `mcp` | `agent` | MCP gateway traffic logs |
| `detection` | `detection` | Threat detection output |
| `experiment` | `experiment`, `usage` | A/B experiment state (only present when experiments are declared) |
| `usage` | `usage` | Compact conclusion-job artifact for lightweight reporting and forecasting |
| `evals` | `usage` | BinEval evaluation results (only present when `evals` are declared) |
| `graders` | `usage`, `graders`, legacy agent artifacts | Default built-ins and optional combined custom results |
| `github-api` | `activation`, `agent` | GitHub API rate limit logs |
| `delivery` | `safe-outputs-items`, `agent-output-fallback`, `usage` | Executed safe-output manifests, compact agent output, and conclusion evidence for delivery reporting |
| `work-queue` | `activation`, `agent` | Queue snapshots, finish intents, and workflow logs for coordinator operation reporting |

```bash
# Download agent and firewall artifacts only
gh aw logs <run-id> --artifacts agent --artifacts firewall
```

The former `outcomes` set was replaced by `delivery` without a compatibility alias. Use `gh aw logs <run-id> --delivery` to report execution evidence, or `--adoption` to include later resource decisions. See [Delivery and adoption](/gh-aw/reference/delivery-adoption/) for evidence and refresh semantics.

## `firewall-audit-logs`

The `firewall-audit-logs` artifact is uploaded by **all firewall-enabled workflows**. It contains AWF (Agent Workflow Firewall) structured audit and observability logs.

When running AWF v0.28.59 or newer, the agent artifact also contains
`awf-resolved-config.json` when AWF publishes `AWF_RESOLVED_CONFIG`. AWF must
publish a path matching
`/run/awf-config-audit/run-<six-alphanumeric>/awf-resolved-config.json`; the
host-side redaction step validates the protected source's ownership, mode, and
regular-file link count, sanitizes sensitive fields, and stages only the
sanitized copy at `/tmp/gh-aw/awf-resolved-config.json` before upload. Older
AWF versions remain compatible and simply omit this file; omission is not
reported as collected evidence.

### Directory Structure

```
firewall-audit-logs/
├── api-proxy-logs/
│   ├── token-usage.jsonl        ← Token usage data (input/output/cache tokens per API request)
│   ├── model-routing.jsonl      ← Model-routing decisions and per-request outcomes
│   └── token-diag.log           ← Token diagnostics JSONL (only when AWF_DEBUG_TOKENS=1)
├── squid-logs/
│   └── access.log               ← Network policy log (domain allow/deny decisions)
├── audit.jsonl                  ← Firewall audit trail (policy matches, rule evaluations)
└── policy-manifest.json         ← Policy configuration snapshot
```

`token-diag.log` is written by the AWF api-proxy `diag()` path (`containers/api-proxy/token-persistence.js`) to `$AWF_TOKEN_LOG_DIR/token-diag.log` (default `/var/log/api-proxy/token-diag.log`). It is only emitted when `AWF_DEBUG_TOKENS=1`, so set that environment variable on the workflow step that runs with AWF enabled when you need token diagnostics.

### Accessing Token Usage Data

**Recommended: Use `gh aw logs`**

```bash
# Download and analyze firewall data
gh aw logs <run-id> --artifacts firewall

# Output as JSON for scripting
gh aw logs <run-id> --artifacts firewall --json
```

**Direct download with `gh run download`:**

```bash
# Download the firewall-audit-logs artifact
gh run download <run-id> -n firewall-audit-logs

# Files are laid out as in the directory structure above
cat firewall-audit-logs/audit.jsonl
```

> [!NOTE]
> Current runs keep `token-usage.jsonl` and `model-routing.jsonl` in the `agent` artifact (`gh run download <run-id> -n agent`, then `agent/sandbox/firewall/logs/api-proxy-logs/`). Older runs use `firewall-audit-logs/api-proxy-logs/`.

### JSON Schemas

The JSONL files in this artifact are described by versioned JSON Schemas published by [github/gh-aw-firewall](https://github.com/github/gh-aw-firewall). Each record includes a `_schema` field (for example `"audit/v0.26.0"`) so consumers can identify the record type and AWF version.

| File | Schema asset | Pinned URL |
|------|--------------|------------|
| `audit.jsonl` | `audit.schema.json` | `https://github.com/github/gh-aw-firewall/releases/download/<tag>/audit.schema.json` |
| `api-proxy-logs/token-usage.jsonl` | `token-usage.schema.json` | `https://github.com/github/gh-aw-firewall/releases/download/<tag>/token-usage.schema.json` |
| `api-proxy-logs/model-routing.jsonl` | See [AWF model-routing audit-log documentation](https://github.com/github/gh-aw-firewall/blob/main/docs/api-proxy-sidecar.md#model-routing-audit-log) | AWF documentation (no separate schema asset) |

Use `releases/latest/download/` in place of a specific tag to track the most recent published release. Schemas are versioned by AWF release tag; consumers should match `_schema` by prefix (for example `_schema.startsWith("audit/")`) so additive changes remain non-breaking.

## `agent`

The unified `agent` artifact contains agent job outputs:

- Agent execution logs
- Safe output data (`agent_output.json`)
- GitHub API rate limit logs (`github_rate_limits.jsonl`)
- Token usage summary (`agent_usage.json`) — aggregated totals only; per-request data is in `sandbox/firewall/logs/api-proxy-logs/`. When AWF records include valid `ai_credits_this_response` and `ai_credits_total` values, the summary preserves those reported values instead of repricing the tokens.
- `otel.jsonl` — OTLP span mirror written by gh-aw's JavaScript span exporters when `observability.otlp` is configured
- `otel-metrics.jsonl` — OTLP metrics mirror included when `observability.otlp` is configured and `GH_AW_OTEL_METRICS` is the literal value `true` (the default). It contains agent-job measurements recorded before upload; other jobs' post-job metrics are exported separately. See [Metrics](/gh-aw/reference/open-telemetry/#metrics).

The AWF API proxy log directory may also contain `token-usage.jsonl` and `model-routing.jsonl`. Both are available to `gh aw audit` and `gh aw logs` in supported artifact layouts.

## `agent-output-fallback`

When uploaded, the small `agent-output-fallback` artifact includes the processed agent output, safe-output records, execution evidence, agent usage, and the three supported `token-usage.jsonl` and `model-routing.jsonl` path variants beneath `sandbox/firewall/logs`, `sandbox/firewall/audit`, and `sandbox/firewall-audit-logs`. Built-in graders run later in conclusion and are stored in `usage`; custom graders run in a separate downstream job and publish the `graders` artifact.

For OTLP configuration, runtime environment variables, and span semantics, see the [OpenTelemetry guide](/gh-aw/reference/open-telemetry/).

## `activation`

The `activation` artifact contains activation job outputs:

- `aw_info.json` — Engine configuration and workflow metadata
- `prompt.txt` — The generated prompt sent to the AI agent
- `github_rate_limits.jsonl` — Rate limit data from the activation job

## `detection`

The `detection` artifact is conditional:

- Bundled JavaScript detector: `detection_result.json`, execution evidence, available `detection_usage.json` / `detection_usage.jsonl` and `detection_harness_retry.json` files, and firewall logs when the firewall is enabled.

The [external detector was replaced in gh-aw v1.4.1](/gh-aw/reference/threat-detection/). Newly compiled workflows use the detector bundled with the setup action. `features.gh-aw-detection` is deprecated and ignored, including when set to `false`. Older locks may still upload inline `detection.log` (historically `threat-detection.log`); recompilation migrates them to structured verdicts. Update custom artifact readers accordingly.

> [!IMPORTANT]
> When the bundled JavaScript detector is used, `detection.log` is not uploaded: it can contain content derived from the untrusted agent transcript that was passed to the detection engine (including secrets the agent may have echoed), so uploading it as a downloadable artifact would be a secret-exfiltration path.

## `experiment`

The `experiment` artifact is uploaded by the activation job only when the workflow frontmatter declares one or more `experiments` entries. It contains:

- `state.json` — Cumulative per-variant invocation counters used to balance A/B assignments across runs

The conclusion job also copies the experiment state (`state.jsonl` or `state.json`) and the current run's `assignments.json` into the `experiment/` directory of the `usage` artifact, so `gh aw audit` can report experiment assignments from the `usage` artifact alone.

### Accessing experiment data

```bash
# Download the experiment artifact for a specific run
gh aw audit <run-id> --artifacts experiment

# Display the A/B experiment section in the audit report
gh aw audit <run-id>
```

The `🧪 A/B Experiments` section of the audit report shows the variant chosen for the run and the cumulative counts:

```
🧪 A/B Experiments
  • style = concise (cumulative: concise:5, detailed:4)
```

See [A/B Experiments](/gh-aw/reference/experiments/) for how to declare experiments in workflow frontmatter.

## `usage`

The `usage` artifact is a compact conclusion-job artifact with workflow-run metadata and token-usage files, so downstream tools can read aggregated usage data without downloading the full `agent` artifact.

Its `activity/summary.json` file uses the `usage-activity-summary/v1` schema. The optional activity sections are additive; the `working_set` and `friction` sections are always written when the calculation step executes. Runs produced before a section shipped simply omit it, and every consumer treats a missing section as unmeasured:

The `ledger.transactions_added` count covers repo-memory ledger appends recorded as `ledger_mutation` items in the downloaded safe-outputs manifest; queued `ledger_append` safe outputs are not counted because they are persisted later in a separate job. It is zero when that manifest is present without ledger mutations and absent when the manifest is unavailable. Ledger compaction runs in Agentic Maintenance, not in agent workflow runs; its plan and apply results appear in the maintenance job summaries.

```json
{
  "schema": "usage-activity-summary/v1",
  "ledger": { "transactions_added": 3 },
  "firewall": { "total_requests": 12, "allowed_requests": 10, "blocked_requests": 2 },
  "gateway": {
    "total_calls": 5,
    "failed_calls": 1,
    "tool_calls": [
      { "tool_call_id": "call-1", "server_name": "github", "tool_name": "issue_read", "request_size": 200, "response_size": 800, "duration_ms": 100, "outcome": "success" }
    ],
    "servers": [ { "server_name": "github", "request_count": 5, "tool_call_count": 5, "failed_calls": 1 } ],
    "tools": [ { "server_name": "github", "tool_name": "issue_read", "call_count": 5, "failed_calls": 1, "avg_duration_ms": 120 } ]
  },
  "integrity": { "total_filtered": 2, "filtered_server_counts": { "github": 2 } },
  "steering": { "total_events": 3, "event_counts": { "token_steering": 2, "timeout_steering": 1 } },
  "working_set": {
    "measurement_state": "measured",
    "rebuild_factor": 3.9,
    "cumulative_input_tokens": 874000,
    "peak_input_tokens": 224000,
    "rebuild_excess_tokens": 650000,
    "invocations": 5
  },
  "friction": {
    "measurement_state": "statistical",
    "canonical_unit": "aic",
    "total_occurrences": 4,
    "counted_occurrences": 3,
    "suppressed_occurrences": 1,
    "cost": { "aic": 1.25, "turns": 1, "tool_calls": 3, "latency_ms": 550 },
    "drivers": [ { "driver": "mcp_tool_error", "class": "tool_failure", "source": "mcp_gateway", "state": "causal", "cost": { "aic": 0.5 } } ],
    "groups": [ { "group_id": "tool_failure", "primary_source": "mcp_gateway", "event_ids": ["mcp_tool_error:call-1"] } ],
    "events": [ { "id": "mcp_tool_error:call-1", "driver": "mcp_tool_error", "group_id": "tool_failure", "state": "causal", "cost": { "aic": 0.5 } } ],
    "unmeasured_drivers": [ { "driver": "firewall_block", "reason": "no_occurrences" } ]
  },
  "safe_outputs": {
    "total_items": 2,
    "items_by_type": { "create_issue": 1, "add_labels": 1 },
    "items": [
      { "type": "create_issue", "provider": "github", "url": "https://github.com/owner/repo/issues/42", "number": 42, "repo": "owner/repo" }
    ]
  }
}
```

MCP `tool_calls` contain quantitative metadata only. Tool-call IDs are replaced with
run-local opaque identifiers, and request and response content is never copied into
the usage artifact. `outcome` is `success`, `failure`, or `incomplete`.

`safe_outputs.items` contains the provider-neutral records from the safe-output manifest.
Each record identifies the provider and operation and includes the available URL, repository,
number, provider ID, human-readable identifier, target, and label details. This lets consumers
reconstruct created GitHub, Jira, Linear, and other provider entities from the usage artifact
without querying those services. Label records include the associated issue or pull request,
label name, and GitHub database or node ID when returned by the API.

The conclusion job derives `gateway` and `integrity` from MCP gateway logs, falling back to `rpc-messages.jsonl` when `gateway.jsonl` is unavailable. These compact aggregates let `gh aw logs --artifacts usage` report MCP call, payload-size, duration, failure, and integrity-filter metrics without downloading raw logs. Cross-run reports include `runs_with_filtered_events`; the existing logs report summary remains the source for the total number of runs.

The `steering` section aggregates AWF API proxy events by normalized event name. `gh aw audit --artifacts usage` exposes these counters in `firewall_token_usage.steering_event_counts`, so steering behavior can be inspected without downloading raw firewall logs.

AWF records each steering notice it delivers as a `steering` field (`type` `ai_credit`, `timeout` or `token`, and `threshold` 80, 90, 95 or 99) on the request's `api-proxy-logs/token-usage.jsonl` record, and the conclusion job copies it onto the matching `firewall.token_usage` event in `usage/aw_session.jsonl`. `gh aw audit` and `gh aw logs --json` list these delivered notices in `steering_notices`, one entry per notice with `type`, `threshold`, `request_id` and `phase` (`agent` or `detection`). AWF versions before v0.28.51 do not write the field, so a missing list means no notice was recorded, not that none was delivered. Notices with a threshold other than exactly 80, 90, 95 or 99 are ignored. When `usage/aw_session.jsonl` cannot be read (for example, a truncated record), the output omits `steering_notices`, sets `steering_notices_unavailable: true`, and adds a warning to the token usage warnings. `gateway_steering_events`, read from the API proxy event log, now includes `ai_credit_steering` warnings and keeps each event's `threshold` and `request_id` when AWF records them.

AWF releases after v0.29.11 send each notice to every conversation in a run, once, and add a "little left" notice when only a few requests' worth of AI credits, or a few minutes, remain. `steering` is still written at most once per threshold per run; a separate `steering_delivery` field (`type`, `trigger` `threshold` or `little_left`, `threshold` or `null`, an opaque 12-character `conversation` key or `null`, and `first`) is written on every delivery. The conclusion job copies it to `steeringDelivery` on the `firewall.token_usage` event, and `gh aw audit` and `gh aw logs --json` list every delivery in `steering_deliveries`, with `type`, `trigger`, `threshold` (`null` for a "little left" notice), `conversation` (`null` when AWF could not key the conversation), `first`, `request_id` and `phase`. Conversation keys are comparable only within one run. Runs on AWF v0.29.11 or older have no deliveries, so `steering_deliveries` is omitted. `gateway_steering_events` entries also carry `trigger` and `conversation` when AWF records them; a "little left" event has `trigger: "little_left"` and no `threshold`.

`rebuild_factor` is `cumulative_input_tokens / peak_input_tokens`, where each invocation contributes the canonical `input_tokens` value from the agent `token_usage.jsonl` record. Cache-read and cache-write fields are not added because provider normalization has already produced that logical input count. The factor is omitted when `measurement_state` is `unavailable`; `partial` means usable records were measured but malformed or unsupported records were ignored.

Working-Set Rebuild Factor measures cumulative context reconstruction relative to peak invocation context. It is an efficiency/trajectory metric, not a measurement of semantic coherence debt and not a predictor of task success. It cannot identify missing task facts or classify outcome quality. The metric is conceptually inspired by [“The Working Set of a Coding Agent: Coherence Debt in Repository-Scale Tasks”](https://arxiv.org/abs/2608.16630), while deliberately limiting the implementation to observable token traffic.

### Friction cost

> **Friction cost** is the estimated avoidable marginal cost attributable to an execution-friction event, relative to the counterfactual execution in which that event did not occur.

The `friction` section holds the precomputed friction cost for failed tool calls, filtered responses, blocked requests, and errored or retried model invocations. The conclusion job computes it once, and `gh aw logs` and `gh aw audit` prefer it when present.

AI credits (`aic`) are the canonical unit. Every other dimension — token classes, turns, tool calls, and latency — is reported only for drivers that support it, and `unsupported` is stated explicitly rather than reported as zero.

Statistical token estimates retain fractional precision across attributed occurrences, then emit integer token counts with deterministic remainder distribution across event records.

#### Attribution states

| State | Meaning |
| --- | --- |
| `measured` | The cost was read directly off the record describing the friction event. |
| `causal` | The cost was taken from the model invocation the event demonstrably caused (the first unconsumed invocation after the event). |
| `statistical` | The cost was apportioned from the mean healthy-invocation cost of the same run. |
| `unavailable` | The driver was detected, but no cost could be attributed with the data available. |
| `unsupported` | The driver cannot express this dimension at all. |

`measurement_state` at the top of the section is the state of the canonical `aic` dimension and equals the weakest state contributing to it. A run with friction sources but no friction reports `measured` with a zero cost; a run with no usable source reports `unavailable`.

Consequently, a counted event with unavailable AIC makes the run-level state `unavailable` even when other events have measured or estimated costs. The numeric cost remains the sum of attributed portions and does not imply that the unattributed portion is zero; `unattributed_occurrences` records occurrences whose AIC could not be attributed.

#### Driver matrix

| Driver | Class | Source | AIC | Tokens | Turns | Tool calls | Latency |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `mcp_tool_error` | `tool_failure` | `mcp_gateway` | derived | derived | unsupported | measured | measured |
| `session_tool_failure` | `tool_failure` | `agent_session` | derived | derived | unsupported | measured | unsupported |
| `integrity_filter` | `integrity_filter` | `mcp_gateway` | derived | derived | unsupported | measured | unsupported |
| `firewall_block` | `network_block` | `firewall` | derived | derived | unsupported | unsupported | unsupported |
| `agent_api_error` | `model_error` | `agent_token_usage` | measured | measured | measured | unsupported | measured |

`measured` means the dimension is read from the friction record itself. `derived` means the dimension is attributed causally when a follow-up invocation can be linked, and statistically otherwise. `unsupported` means no data source expresses that dimension for the driver. Firewall-block costs have no invocation-level causal link, but AIC and tokens are statistically estimated from healthy invocations when that baseline is available; otherwise those dimensions are unavailable. Drivers whose source is absent, or that produced no occurrences, are listed in `unmeasured_drivers` with a `no_occurrences` or `source_unavailable:<source>` reason.

When `total_run_aic_partial` is `true`, `total_run_aic` sums only invocations with AIC telemetry, and `friction_ratio` divides attributed friction AIC by that partial denominator. Because the numerator can include causal or statistical estimates, this ratio can exceed `1` and must not be interpreted as a bounded share of full run cost. Malformed token-usage records make the run total and ratio unavailable rather than publishing a misleading partial denominator.

#### Causal grouping and double counting

Events are grouped by causal class (`group_id`) so that the same underlying failure observed by several sources is counted once. Within a group, sources are ranked by fidelity — `agent_token_usage`, then `mcp_gateway`, then `agent_session`, then `firewall` — and the highest-fidelity source owns the overlapping occurrences. Lower-fidelity sources contribute only the occurrences they observed in excess, reported as `counted_occurrences` with the remainder in `suppressed_occurrences` and `suppressed_by`. A single model invocation is likewise linked to at most one friction event across the whole run, so causal attribution can never bill the same AI credits twice. Grouping depends only on the observed counts and a fixed fidelity order, so the same input always produces the same output.

The `event_ids` list references only entries included in the capped `events` array. A group with omitted IDs sets `event_ids_truncated` to `true`; its occurrence and cost aggregates still include every event.

#### Uncertainty

Each dimension carries an `uncertainty` entry with its `state`, the `method` used (`direct_record`, `next_invocation_linkage`, `mean_invocation_apportionment`, or `none`), a `confidence` bucket, the `sample_size` behind the estimate, and bounds where supported. Measured bounds equal the observed value. Causal estimates range from zero to the linked invocation cost because the exact counterfactual is not observable. Statistical estimates use a 95% interval based on the relative standard error of healthy invocations; bounds are omitted when fewer than two healthy invocations were available.

Friction cost is an efficiency signal, not an attribution of blame, a claim that the underlying action was unnecessary, or a prediction of task success. Statistical attribution assumes the cost of recovering from friction resembles the average invocation of the same run, which is an approximation, not a measurement.


The `usage` artifact also carries experiment and evals data when the workflow declares them, so `gh aw audit --artifacts usage` can mine both without downloading other artifacts:

- `experiment/state.jsonl`, `experiment/state.json`, `experiment/assignments.json` — A/B experiment state and the current run's variant assignments
- `evals.jsonl`, `evals/token_usage.jsonl`, `evals/execution.json` — BinEval results, evals token usage, and evals execution evidence
- `agent/model-routing.jsonl` — AWF routing records, copied when present so `gh aw audit` and `gh aw logs` can report routing from the usage artifact alone
- `detection/detection_result.json` — When threat detection is enabled, the detection job result, conclusion, categorized failure reason, and validated threat verdict flags (when available). Raw detector reasons and logs are not copied into this file. `gh aw audit --artifacts usage` reports failed or warned detection and detected threats as security findings.

### Accessing usage data

Token-usage files are diagnostic data produced in the agent runtime. Their mirrored AIC fields support usage reporting and analysis, but are not sufficient evidence to classify a provider failure as a trusted budget-enforcement event.

```bash
gh aw logs <run-id> --artifacts usage
# or: gh run download <run-id> -n usage
```

## `uas.jsonl`

When the conclusion job generates a unified agentic session, it uploads `uas.jsonl` as a plain JSON Lines file, not a ZIP. Download it from the **Artifacts** section of the workflow run summary. Reusable workflows prefix the filename with `call-<activation-check-run-id>-` to distinguish invocations.

The same session remains available as `aw_session.jsonl` inside the `usage` ZIP for `gh aw logs`, `gh aw audit`, and GitHub Enterprise Server, where the separate unarchived upload is not supported.

### Download from the command line

`gh run download RUN_ID -n uas.jsonl` fails because GitHub CLI tries to unzip the file ([cli/cli#13012](https://github.com/cli/cli/issues/13012)). To retrieve the session from the `usage` ZIP, run:

```bash
gh aw sessions download RUN_ID --repo OWNER/REPO -o aw_session.jsonl
```

To download the unarchived artifact itself, look up its ID with the REST API. For a reusable workflow invocation, replace `uas.jsonl` in the filter with the full `call-<activation-check-run-id>-uas.jsonl` artifact name. Despite the `/zip` suffix, the download endpoint returns raw JSON Lines for this artifact.

```bash
id=$(gh api --paginate repos/OWNER/REPO/actions/runs/RUN_ID/artifacts \
  --jq '.artifacts[] | select(.name == "uas.jsonl") | .id') &&
  test -n "$id" &&
  gh api "repos/OWNER/REPO/actions/artifacts/$id/zip" > uas.jsonl
```

## `evals`

The `evals` artifact is uploaded by the evals job only when the workflow frontmatter declares one or more `evals` entries. It is not present on runs without evals and contains:

- `evals.jsonl` — Per-question BinEval evaluation results (`YES`, `NO`, or `UNKNOWN`) produced by running the declared evaluation questions against the agent output. `UNKNOWN` means the available evidence does not support a `YES` or `NO` answer; it is not a passing result.

The conclusion job downloads these results and records each current-run result as
an `eval.result` event in `aw_session.jsonl` inside the `usage` artifact. The event
retains the eval ID, answer, model, run ID, experiment assignments when supplied,
observed timestamp, and source provenance. Raw evaluation questions are omitted.
Skipped eval jobs do not produce synthetic results. See the
[unified session specification](/gh-aw/specs/unified-agent-session-specification/#eval-result-recording-2026-10-16-sample)
for live-run verification and a dated answer-distribution sample.

### Accessing evals data

```bash
gh aw logs <run-id> --artifacts evals
# or: gh run download <run-id> -n evals
```

The `gh aw audit` command exposes an `--evals` flag that skips runs without evals results and automatically downloads the evals artifact when `--artifacts` is narrowed:

```bash
# Audit only runs that contain evals results
gh aw audit <run-id> --evals
```

### Counting answers in the unified session

Download the `usage` artifact and count only `eval.result` events, not the
separate `evals.jsonl` copy as well:

```bash
gh run download <run-id> -n usage -D usage
jq -s '
  [.[] | select(.type == "eval.result") | .data.answer] as $answers
  | {total: ($answers | length),
     YES: ([$answers[] | select(. == "YES")] | length),
     NO: ([$answers[] | select(. == "NO")] | length),
     UNKNOWN: ([$answers[] | select(. == "UNKNOWN")] | length)}
' usage/aw_session.jsonl
```

The denominator is recorded eval answers, not workflow runs. A skipped eval job
contributes zero answers. Keep `UNKNOWN` separate from both `YES` and `NO`.

## Grader files

The conclusion job computes [default built-in graders](/gh-aw/experimental/trace-graders/#default-graders) after collecting
the redacted unified session. Results live under `graders/` in the `usage`
artifact, alongside `aw_session.jsonl`. Custom JavaScript, including reserved
operational-value JavaScript, runs only in a separate downstream job, publishing
a standalone `graders` artifact with combined built-in and custom results.
Custom graders do not run in the agent job. The files are:

- `grader_manifest.json` — The configured graders with their unit, direction, and threshold
- `grader_results.json` — Validated results, including the full ordered operational-value `metrics` array when configured

### Accessing graders data

`gh aw logs --graders` and `--artifacts graders` include both the conclusion job's
`usage` artifact and the separate job's `graders` artifact. Workflow-call-prefixed
names are matched automatically. The combined custom artifact is preferred when
present; built-ins remain available for runs without custom graders.

```bash
# Download the artifacts that carry grader results
gh aw logs <run-id> --artifacts graders

# Or with gh run download against the actual artifacts
gh run download <run-id> -n usage
```

`gh aw audit` reports grader outcomes in its console output and includes them in the JSON report under the `graders` key (results, plus `total`, `passed`, `failed`, `error_count`, and `unavailable_count`). Grader manifest and result events are also included in the unified session. Historical runs may retain grader files in agent artifacts.

The usage manifest includes `customGraders` IDs only, never custom source.
Audit conditionally downloads the optional `graders` artifact when these IDs
are registered and prefers its combined results, including for cached reports.
If that artifact is absent, built-in results remain available. The standalone
manifest also omits executable source; it does not replace the conclusion session.

## Naming Compatibility

Artifact names changed between upload-artifact v4 and v5. The `gh aw logs` and `gh aw audit` commands handle both naming schemes transparently:

| Old Name (pre-v5) | New Name (v5+) | File Inside |
|--------------------|----------------|-------------|
| `aw_info.json` | `aw-info` | `aw_info.json` |
| `safe_output.jsonl` | `safe-output` | `safe_output.jsonl` |
| `agent_output.json` | `agent-output` | `agent_output.json` |
| `prompt.txt` | `prompt` | `prompt.txt` |
| `threat-detection.log` | `detection` | `detection.log` (historical inline runs only) |

Single-file artifacts are automatically flattened to root level regardless of their artifact directory name. Multi-file artifacts (`firewall-audit-logs`, `agent`, `activation`, `experiment`, and `detection` when the bundled JavaScript detector is enabled) retain their directory structure.

## Workflow Call Prefixes

When workflows are invoked via `workflow_call`, GitHub Actions prepends a short hash to artifact names (e.g., `abc123-firewall-audit-logs`). The CLI handles this automatically by matching artifact names that end with `-{base-name}`.

```bash
# Both are recognized as the firewall artifact:
# firewall-audit-logs, abc123-firewall-audit-logs
```

## Learn More

See [Audit Commands](/gh-aw/reference/audit/) for downloading and analyzing workflow run artifacts, [Cost Management](/gh-aw/reference/cost-management/) for token-usage and spend reporting, [Network](/gh-aw/reference/network/) for firewall configuration, and [Compilation Process](/gh-aw/reference/compilation-process/) for how workflows upload artifacts.
