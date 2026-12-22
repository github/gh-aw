# ADR-84414: Azure Workload Identity for Direct OTLP Export to Azure Monitor

**Date**: 2026-12-04
**Status**: Draft
**Deciders**: Unknown

---

### Context

gh-aw exports OpenTelemetry traces, logs, and metrics over OTLP. Before this change, `observability.otlp.workload-identity` supported only `provider: google` (see [ADR-50184](50184-otlp-export-auth-via-google-workload-identity-federation.md)). Teams that use Azure Monitor had two options: store a long-lived credential (a static `Authorization` header in `observability.otlp.endpoint.headers`), or run an OpenTelemetry Collector to handle authentication. Both add operational burden, and the first adds standing secret exposure.

Azure Monitor accepts OTLP natively through a Data Collection Endpoint (DCE) and Data Collection Rule (DCR), authenticated with Microsoft Entra ID bearer tokens. GitHub Actions OIDC federation to Entra is the standard keyless pattern, and gh-aw already uses it for inference connectors (`connector_azure_oidc.cjs`). Azure Monitor also ingests OTLP metrics on a separate `*.metrics.ingest.monitor.azure.*` host, so a single `endpoint` cannot route all three signals. The proposal is tracked in issue #84409, and this PR implements it.

### Decision

We will add `provider: azure` to `observability.otlp.workload-identity` with these fields: `azure-tenant-id` and `azure-client-id` (required UUIDs, or `${{ }}` expressions checked at runtime), plus optional `azure-cloud` (`public` by default, `usgovernment`, or `china`), and `audience` (default `api://AzureADTokenExchange`).

Each exporting job will:

1. Request a GitHub Actions OIDC token for the configured audience through `core.getIDToken`. The job needs `id-token: write`.
2. Exchange that assertion at the cloud's Entra authority (`/{tenant}/oauth2/v2.0/token`) using the client-credentials grant with a JWT-bearer client assertion. The requested scope is pinned per cloud (`https://monitor.azure.{com|us|cn}/.default`) and is not configurable. The implementation lives in `actions/setup/js/exchange_otlp_azure_workload_identity.cjs` and is embedded in `pkg/workflow/js/`.
3. Mark the assertion and the resulting access token as secrets, and pass the access token to the in-process exporter.

Endpoint validation applies at compile time and at runtime. With `provider: azure`, every trace/log endpoint and every metrics URL must be an HTTPS ingestion host under the selected cloud's `.ingest.<monitor-domain>` suffix, with no userinfo, fragment, or non-443 port. Plain HTTP is allowed only for literal loopback destinations. Expressions (`${{ }}`) are deferred to runtime and re-validated there.

To route metrics, we add `metrics-endpoint` (string form) and `metrics-url` (object and array entries). The runtime uses the canonical `metrics_url` key. Static metrics URLs must use HTTPS or loopback HTTP.

Azure stream paths (`/streams/Microsoft-OTLP-{Traces|Logs|Metrics}/otlp`) are rewritten to the stream matching the signal being exported.

Because bearer-authenticated exports carry credentials, redirects are rejected for them. The fetch path uses `redirect: "error"`, and the curl path runs with `--disable` and without `--location`. Exports without a bearer `Authorization` header keep the existing redirect behavior.

The compiler adds the selected cloud's Entra authority host and the configured trace and metrics ingestion hosts to the network allowlist.

The token is exchanged once per job before setup. Entra access tokens typically last 60–90 minutes, so the exchange step also exports non-secret refresh metadata (tenant, client, cloud, audience, expiry, and a SHA-256 of the minted token). Before each export, the exporter refreshes the gh-aw-minted token when it is within five minutes of expiry (the default refresh offset of the Azure SDKs for .NET, Python and Go) by requesting a new GitHub OIDC token and repeating the Entra exchange. It also forces one refresh and retries once after HTTP 401. Refreshes are single-flight per process with a 30-second failure cooldown, never replace user-supplied `Authorization` headers, and fail open: on failure, the exporter keeps the current token, logs one warning, and the job continues. Processes without the GitHub OIDC request environment, such as the agent sandbox and MCP servers, cannot refresh, so their exports after expiry are still dropped.

This change applies only to gh-aw's in-process exporter. Child engines and the MCP gateway keep their own exporter configuration.

### Alternatives Considered

#### Alternative 1: Static Entra Client Secret or Bearer Token in Endpoint Headers

Users could store a client secret or a pre-minted bearer token as an Actions secret and pass it through the existing `headers` map. This requires no new code. It does require long-lived credential management and rotation, exposes a standing credential if the repository is compromised, and contradicts the secretless goal set by ADR-50184.

#### Alternative 2: Run an OpenTelemetry Collector (or Proxy) That Performs the Token Exchange

A collector or Azure-side proxy could hold the federation logic and forward to Azure Monitor. This keeps gh-aw unchanged, but it adds infrastructure that teams must deploy, secure, and maintain for each workflow environment. The issue explicitly identifies this as the current workaround.

#### Alternative 3: Single `endpoint` With Stream Rewriting Only

Rewriting the stream path alone would avoid a metrics-specific field. Azure Monitor metrics ingestion uses a separate `*.metrics.ingest.monitor.azure.*` host, so a single endpoint cannot reach it. This option was rejected for that reason.

### Consequences

#### Positive
- Keyless authentication: no stored Entra secret, and the access token is short-lived and scoped to Monitor.
- No collector to deploy or operate for Azure Monitor export.
- Parity with the existing Google provider and with Azure federation used by inference connectors.
- Cloud authority and scope are pinned per cloud, and endpoints are constrained to that cloud's ingestion domains at both compile time and runtime, which limits credential exfiltration to misconfigured endpoints.
- Redirect rejection for bearer exports prevents forwarding tokens to unvetted destinations.

#### Negative
- Each exporting job performs an extra OIDC mint and Entra token exchange before exporting, adding latency per job.
- Jobs must grant `id-token: write`, which is a broader permission than a static-header setup requires.
- The network surface expands to the Entra authority and Azure Monitor ingestion hosts, which the compiler adds to the allowlist.
- Steps that run with the GitHub OIDC request environment refresh the token automatically. Telemetry exported after expiry from processes without that environment (agent sandbox, MCP servers) is still lost for jobs that outlive the token lifetime (typically 60–90 minutes).
- Child engines and the MCP gateway do not inherit the Azure metrics routing, so exports from those components can diverge from the in-process configuration.
- The frontmatter key (`metrics-url`) and the runtime key (`metrics_url`) differ, which adds a translation step that future changes must keep consistent.

#### Neutral
- The Azure validator and the Google validator are mutually exclusive with the GitHub App token path, as is the existing Google provider.
- `validateOTLPMetricsURLs` runs for all providers, so the metrics URL rules also apply to Google-configured workflows.

---

*ADR drafted by the Design Decision Gate from PR #84414 evidence. Review and finalize before changing status from Draft to Accepted.*
