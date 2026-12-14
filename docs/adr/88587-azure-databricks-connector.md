# ADR-88587: Azure Databricks Connector via Managed MCP and an Azure OIDC Job Writer

**Date**: 2026-12-14
**Status**: Draft
**Deciders**: sudivate (PR author)
**Related**: [PR #88587](https://github.com/github/gh-aw/pull/88587), [Issue #88586](https://github.com/github/gh-aw/issues/88586), [ADR-74077](74077-declarative-connectors-replace-native-provider-integrations.md), [ADR-80825](80825-extend-azure-oidc-to-reads-remote-mcp-and-safe-outputs.md)

## Context

Teams that keep data in Azure Databricks want agentic workflows to:
- answer questions over Unity Catalog data, such as data-quality, cost and telemetry reports;
- hand off to an existing Databricks job, such as a refresh, backfill or retraining.

Before this connector, that meant:
- a hand-written `mcp-servers` entry for reads;
- a custom safe-output job for the job run.

Nothing in that setup bounded which jobs could be started, and it did not separate the reader identity from the writer identity.

Databricks hosts managed MCP servers per workspace:
- SQL: `/api/2.0/mcp/sql`, exposing `execute_sql`, `execute_sql_read_only` and `poll_sql_result`.
- Genie: `/api/2.0/mcp/genie/{space}`, whose native tool names embed the space ID.

These servers accept Entra tokens for the Azure Databricks first-party resource `2ff814a6-3304-4ab8-85cb-cd0e6f879c1d`. A job run is `POST /api/2.1/jobs/run-now`, which returns `run_id` and is not idempotent.

ADR-80825 added `azure-oidc` for connector reads, remote MCP and safe outputs. Until now no built-in connector used an `azure-oidc` safe-output writer.

Forces:

- **Agent-chosen SQL:** queries must not be able to write, whatever the reader's Unity Catalog grants.
- **Writer isolation:** the writer identity must never be available during the agent phase.
- **Bounded jobs:** only jobs the workflow author approved may run, and a run must never be retried.
- **No custom code:** the connector must be a declaration with no provider runtime code. The only shared change allowed is a small, generic import-schema extension.
- **Body-plain footer:** agent-supplied text published through `body-plain` carries a protected footer of up to about 500 characters (about 480 measured in CI). The footer counts against `maxLength`.

## Decision

Add an experimental, declaration-only connector, `.github/workflows/connectors/azure-databricks.md`.

1. **Reads through hosted managed MCP, read-only methods only.**
   - `mcp-servers.sql` is `readOnly: true` and exposes only `execute_sql_read_only` (one statement, 1–4000 characters) and `poll_sql_result` (a pattern-checked `statement_id`). The write-capable `execute_sql` is not declared.
   - Databricks enforces read-only server-side (`OP_NOT_SUPPORTED_READ_ONLY`). Unity Catalog grants on the reader principal bound what can be read.
   - `mcp-servers.genie` binds one Genie space through an import input.
   - Responses are limited to 262144 bytes.
2. **Two app-only `azure-oidc` credentials, bound to phases.**
   - `reader` is used in the agent phase; `job-runner` in the safe-output phase.
   - Both request the scope `2ff814a6-3304-4ab8-85cb-cd0e6f879c1d/.default`, using different client IDs.
   - The writer's federated credential trusts only the subject of the literal `safe-outputs.environment`.
3. **One protected effect, `run-job`.**
   - The `job-id` input must match a grant in `resources.jobs`; this is checked before any credential is resolved.
   - `reason` is 1–2000 characters with `sanitize: body-plain`.
   - The response must contain `run_id`, it must be an integer, and only that field is projected.
   - The effect is never retried. Staged mode acquires no token.
4. **Sizing `reason` for the footer.** `maxLength` is 2000 rather than a tighter value so that agent text survives the footer. Databricks limits `job_parameters` to 10,000 bytes, so 2000 is well within range.
5. **Pass MCP results through unchanged.**
   - The Databricks SQL MCP returns failed statements as `isError: false`, with `status.state: FAILED` in the payload.
   - The connector documents this for prompt authors and does not reinterpret results.
6. **Constrain bound values with import-schema patterns.**
   - The workspace `host` and `genie-space` are fixed into endpoint URLs and native tool names, so they are checked at compile time against anchored patterns: `^adb-[0-9]+\.[0-9]+\.azuredatabricks\.net$` and `^[0-9a-f]{32}$`.
   - Import-schema had no `pattern` keyword, so this PR extends the shared contract: string inputs accept `pattern`, a Go RE2 expression of at most 1024 bytes, and the JSON schema now exposes top-level `maxLength` and `pattern`.
   - Patterns apply only to supplied `with` values, not to defaults.

## Alternatives Considered

1. **A custom MCP server wrapping the Databricks REST APIs.** Rejected.
   - It adds runtime code to build, host and review.
   - It duplicates the hosted managed MCP.
   - Any write tool it exposed would let the agent write during its own run: before threat detection, without environment approval and without staging. Databricks grants limit *what* the identity can do, not *when* or *who* triggers it.
2. **A raw `mcp-servers` entry plus a custom safe-output job.** Rejected as the shipped route; it still works for reads. It lacks:
   - grant checks before credentials are resolved;
   - phase-bound reader and writer credentials;
   - credential-free staging;
   - response checks;
   - reuse through `imports: uses:`.
3. **Declaring `execute_sql` and relying on Unity Catalog grants alone.** Rejected. A misgranted reader would then turn agent-chosen SQL into writes. The read-only method adds a server-side guarantee that does not depend on grants.
4. **One Entra identity for reads and job runs.** Rejected, for the same reasons as ADR-80825 alternative 4.
5. **Mapping `status.state: FAILED` to a tool error inside the connector.** Deferred.
   - Declarations cannot rewrite hosted MCP results.
   - The correct fix is for Databricks to set `isError: true`.
   - A declarative error predicate for hosted MCP tools is a possible separate proposal.
6. **Unity Catalog function and Vector Search MCP servers, waiting for runs, and an inference profile.** Out of scope.
   - Unity Catalog function and Vector Search tool names and inputs are specific to each resource.
   - Waiting for a run and reading its output would need extra methods.
   - Inference through the Databricks AI Gateway is a separate profile.

## Consequences

**Positive**

- Databricks reads and job hand-offs need no stored secrets or personal access tokens (PATs).
- Agent-chosen SQL cannot write, enforced server-side.
- Only granted job IDs can run. The writer token exists only in `safe_outputs`, and staged runs acquire none.
- No provider runtime code. The only shared-infrastructure change is the generic import-schema `pattern` keyword (and top-level `maxLength` in the JSON schema), which any shared workflow can use. Reuse uses a typed `import-schema`.
- Live validation against a real workspace covered:
  - SQL and Genie reads, and a write rejected server-side;
  - staged `run-job` with no token or run;
  - live `run-job` through a protected environment.

**Negative**

- The connector is experimental and depends on Databricks managed MCP, a workspace preview feature. Native tool names, especially the Genie names that embed the space ID, may change.
- Failed SQL statements are reported with `isError: false`, so session audits and graders count them as successful until Databricks changes this.
- Job runs execute as the job owner or run-as identity, so Databricks run metadata does not show the writer principal.
- Operators provision two Entra apps, federated credentials and a protected environment, and grant `CAN_MANAGE_RUN` per job.
- The body-plain footer still consumes up to about 500 characters of `reason` (about 480 measured in CI). The shared-infrastructure issue (silent trimming) is not solved here.
- Databricks `run_id` is an int64. The bundled Node runtime rejects JSON numbers above 2^53 − 1 for the whole response, so such a run would start but the effect would report failure. A declaration cannot project the number as a string; fixing this needs a shared-runtime change.
