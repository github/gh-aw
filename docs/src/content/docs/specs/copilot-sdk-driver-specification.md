---
title: Copilot SDK Driver Specification
spec: true
description: Formal W3C-style specification for Copilot SDK driver configuration, environment variables, permission checks, and logging requirements
sidebar:
  order: 1365
---

# Copilot SDK Driver Specification

**Version**: 2.7.0<br />
**Status**: Draft Specification  
**Latest Version**: [copilot-sdk-driver-specification](/gh-aw/specs/copilot-sdk-driver-specification/)  
**Editor**: GitHub Agentic Workflows Team

---

## Abstract

This specification defines the normative behavior of a Copilot SDK driver that runs an agent session against a Copilot SDK endpoint and emits session telemetry. The specification is language agnostic and focuses on environment variable contracts, permission-checking policy, required logging behavior, and connection-token propagation between the harness-managed sidecar and the driver. Non-normative examples use TypeScript. Conforming implementations provide deterministic permission enforcement, auditable diagnostics, and interoperable runtime behavior across host environments.

## Status of This Document

This section describes the status of this document at the time of publication. This is a draft specification and may be updated, replaced, or made obsolete by other documents at any time.

This document is governed by the GitHub Agentic Workflows project specifications process.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Driver Execution Model](#3-driver-execution-model)
4. [Configuration and Environment Variables](#4-configuration-and-environment-variables)
5. [Permission Checking Model](#5-permission-checking-model)
6. [Logging Requirements](#6-logging-requirements)
7. [Error Handling and Exit Behavior](#7-error-handling-and-exit-behavior)
8. [Compliance Testing](#8-compliance-testing)
9. [Appendices](#9-appendices)
10. [References](#10-references)
11. [Sync Notes](#sync-notes)
12. [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

The Copilot SDK driver provides a host-independent contract for starting a Copilot SDK client session, sending a prompt, handling tool permissions, and producing structured operational logs.

### 1.2 Scope

This specification covers:

- Driver configuration inputs and runtime environment variables
- Permission request evaluation and deny/allow behavior
- Required lifecycle and policy-denial logging
- Required error handling and process exit semantics

This specification does NOT cover:

- Copilot model quality or response content guarantees
- Host workflow compiler internals
- SDK transport protocol internals beyond driver-facing inputs

### 1.3 Design Goals

A conforming implementation MUST:

- Remain language agnostic in externally visible behavior
- Provide explicit and testable permission decisions
- Produce consistent, audit-friendly logs for runtime and policy events
- Fail fast on missing required configuration in standalone mode

---

## 2. Conformance

### 2.1 Conformance Classes

A **conforming driver implementation** satisfies all MUST, REQUIRED, and SHALL requirements in this specification.

A **partially conforming driver implementation** satisfies all MUST requirements in Sections 4, 5, and 7 but MAY omit optional diagnostics in Section 6.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

### 2.3 Compliance Levels

Implementations MUST support:

- **Level 1 (Required)**: Required environment variables, session startup, prompt dispatch, and exit behavior
- **Level 2 (Standard)**: Permission checking model and denial diagnostics
- **Level 3 (Complete)**: Full lifecycle logging and structured event serialization interoperability

---

## 3. Driver Execution Model

### 3.1 Runtime Mode

For extension integrations, a driver implementation MUST support **standalone mode** (executable entry point that reads configuration from environment variables). Embedded callable APIs are out of scope for this specification.

### 3.2 Session Lifecycle

A conforming implementation MUST execute the following sequence:

1. Resolve runtime configuration.
2. Start SDK client connection.
3. Create a session.
4. Register event handlers.
5. Send prompt and await completion.
6. Return success/failure result.
7. Perform best-effort cleanup of stream/session/client resources.

### 3.3 Event Persistence

A complete implementation (Level 3) SHOULD serialize non-ephemeral session events to a JSON Lines stream compatible with downstream timeline rendering.

The built-in driver retains native event envelopes and payloads, including user
messages, reasoning, errors, tool outcomes, and unknown non-ephemeral extensions.
It also captures the ephemeral `assistant.usage`, `assistant.message_delta`,
`assistant.reasoning_delta`, `model.call_failure`, and workflow lifecycle observations needed to
recover accounting and interrupted conversations. Other ephemeral events are
not persisted. Canonical conversion happens in the Copilot session adapter;
missing timestamps, tool outcomes, and metrics are not synthesized by the driver.
Default summaries continue to omit user prompts.

Bootstrap and collection retain independently parseable native observations
from malformed JSONL and record an explicit collection warning. A usable partial
native trace is not replayed together with fallback stdio. When fallback is
needed, exact identified copies are deduplicated within their observed session;
conflicting payloads and independent retry or child observations remain available.

### 3.4 Harness Connection Token Flow

When SDK mode is enabled (`COPILOT_SDK_URI` is set), the harness MUST generate a per-run `COPILOT_CONNECTION_TOKEN` and MUST pass the same token value to both:

1. The harness-managed Copilot sidecar process
2. The SDK driver subprocess environment

The SDK driver MUST treat `COPILOT_CONNECTION_TOKEN` as a required input and MUST fail fast with non-zero exit when it is missing.

The harness MUST NOT propagate platform authentication secrets such as `GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, or `GH_TOKEN` into the SDK driver subprocess environment. Driver processes run in a secret-isolated environment and MUST NOT rely on or attempt to read platform authentication tokens.

### 3.5 Workflow Skill Registration

The built-in driver explicitly supplies the staged workflow skill root
`/tmp/gh-aw/.github/skills` through the SDK's `skillDirectories` configuration
when that directory exists, enabling skills without ambient configuration
discovery. This includes inline skills and installed frontmatter skills.
Repository and home-directory skill roots are not added automatically.
Missing staging directories produce an empty explicit list; a staged root that
is a file or symbolic link fails session creation. This is a hard failure with
`exitCode: 1` and a `session.error` event, not a warning or silent skip.
Skill registration does not grant additional shell permissions or change the
tool-denial limit.

---

## 4. Configuration and Environment Variables

### 4.1 Standalone Environment Variables

In standalone mode, the implementation MUST enforce the following contract:

| Variable                      | Required | Description                                               | Default / Validation                                                                                         |
| ----------------------------- | -------- | --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `GH_AW_PROMPT`                | Yes      | Path to prompt file                                       | MUST exist and be readable                                                                                   |
| `COPILOT_SDK_URI`             | Yes      | SDK endpoint URI                                          | MUST be non-empty                                                                                            |
| `COPILOT_CONNECTION_TOKEN`    | Yes      | Per-run shared token generated by the harness in SDK mode | MUST be non-empty in the driver environment                                                                  |
| `COPILOT_MODEL`               | Yes      | Model to use (e.g. `gpt-4o`, `claude-sonnet-4`)          | MUST be non-empty; implementations MUST fail fast when unset                                                 |
| `COPILOT_SDK_SEND_TIMEOUT_MS` | No       | Send timeout in milliseconds                              | Input SHOULD be a positive integer; gh-aw typically sets this from workflow `timeout-minutes`; default `600000`; implementations MUST fall back on invalid values |
| `GH_AW_MAX_TOOL_DENIALS`      | No       | Maximum repeated tool denials before aborting inference | Input SHOULD be a positive integer; default `5`; implementations MUST fall back on invalid values |
| `COPILOT_SDK_LOG_LEVEL`       | No       | Log level hint for the driver's own output                | gh-aw may set this for custom drivers; valid values: `none`, `error`, `warning`, `info`, `debug`, `all`; invalid values MUST fall back to `warning`; MUST NOT be passed to the npm SDK client |
| `GITHUB_WORKSPACE`            | No       | Working directory hint                                    | SHOULD be used when present                                                                                  |

> **Note**: Platform authentication tokens (`GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, `GH_TOKEN`) are NOT available in the SDK driver subprocess environment. Driver implementations MUST NOT reference or depend on these variables.

### 4.2 Connection Token Requirement and Token Isolation Policy

`COPILOT_CONNECTION_TOKEN` is a harness-generated per-run secret used by the SDK driver to authenticate to the harness-managed sidecar session.

In SDK mode, a conforming implementation:

- MUST generate a token value with sufficient entropy for local authentication.
- MUST propagate the same token to sidecar and driver processes for a given run.
- MUST require the token in the driver process environment before creating `RuntimeConnection`.
- MUST NOT log the raw token value.

The SDK driver subprocess runs in a secret-isolated environment. As a result:

- `COPILOT_CONNECTION_TOKEN` is the **only** authentication token a driver MUST use.
- A driver SHOULD NOT attempt to read `GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, or `GH_TOKEN` from its environment.
- A driver MUST NOT use a GitHub platform token as a substitute or supplement for `COPILOT_CONNECTION_TOKEN`.
- If a driver encounters an absent `GITHUB_TOKEN` or `COPILOT_GITHUB_TOKEN`, it MUST NOT treat this as an error condition. The absence of these variables is expected and normal.

### 4.3 Timeout Environment Variable

`COPILOT_SDK_SEND_TIMEOUT_MS` controls maximum send wait duration for prompt completion in standalone mode.

When gh-aw hosts the driver, it generally derives and injects this variable from workflow `timeout-minutes` (exposed to the harness as `GH_AW_TIMEOUT_MINUTES`) so SDK completion stays below the step timeout budget.

A conforming driver implementation MUST treat `COPILOT_SDK_SEND_TIMEOUT_MS` as milliseconds and MUST apply the default value (`600000`) when unset, non-numeric, or non-positive.

### 4.4 Log-Level Environment Variable

`COPILOT_SDK_LOG_LEVEL` is a host-provided hint for the driver's own logging. A driver that uses it MUST accept only `none`, `error`, `warning`, `info`, `debug`, or `all`, and MUST otherwise fall back to `warning`. The built-in driver does not use it.

A driver attaches to a runtime that the harness has already started with its own log level. It MUST NOT pass `observability.logLevel` to the npm SDK client: the bundled `@microsoft/copilot-sdk` rejects runtime startup options for an attached runtime, and the driver fails before connecting.

### 4.5 Tool-Denials Guardrail Environment Variable

`GH_AW_MAX_TOOL_DENIALS` controls the catastrophic tool-denials
guardrail in SDK mode. A conforming driver implementation MUST count
repeated tool refusals (permission denials), and MUST stop
inference once the configured threshold is reached. When unset,
non-numeric, or non-positive, implementations MUST apply the default
value (`5`).

This counting requirement tightens the specification to match the existing gh-aw reference implementation in `actions/setup/js/copilot_sdk_session.cjs` and the current `copilot_sdk_driver.test.cjs` guardrail coverage. It does not change gh-aw runtime behavior, but implementations that previously treated denial counting as optional would need to align with this clarified conformance requirement.

### 4.6 TypeScript Example (Non-Normative)

Prerequisite: install [`@microsoft/copilot-sdk`](https://www.npmjs.com/package/@microsoft/copilot-sdk) in the runtime where this example executes.

```ts
import { readFile } from "node:fs/promises";
import { CopilotClient, RuntimeConnection } from "@microsoft/copilot-sdk";

const promptPath = process.env.GH_AW_PROMPT;
const sdkUri = process.env.COPILOT_SDK_URI;
const connectionToken = process.env.COPILOT_CONNECTION_TOKEN;
const model = process.env.COPILOT_MODEL;
if (!promptPath || !sdkUri || !connectionToken || !model) {
  throw new Error("Missing required standalone environment variables.");
}

const rawTimeoutValue = process.env.COPILOT_SDK_SEND_TIMEOUT_MS;
const sendTimeoutMs = rawTimeoutValue && /^[1-9]\d*$/.test(rawTimeoutValue) ? Number(rawTimeoutValue) : 600000;
const workingDirectory = process.env.GITHUB_WORKSPACE || process.cwd();
const prompt = await readFile(promptPath, "utf8");

const endpoint = new URL(sdkUri);
const port = endpoint.port || (endpoint.protocol === "http:" ? "80" : "");
if (!port || !["http:", "tcp:"].includes(endpoint.protocol)) {
  throw new Error("COPILOT_SDK_URI must identify a plaintext HTTP endpoint or a TCP endpoint with an explicit port");
}
const client = new CopilotClient({
  mode: "coding-agent",
  runtime: RuntimeConnection.forTcp(endpoint.hostname.replace(/^\[|\]$/g, ""), Number(port), { connectionToken }),
});

await client.start();
try {
  const session = await client.createSession({ model, workingDirectory });
  const response = await session.sendAndWait({ prompt }, sendTimeoutMs);
  console.log(response);
  await session.disconnect();
} finally {
  await client.stop();
}
```

---

## 5. Permission Checking Model

### 5.1 Permission Configuration

The effective permission configuration supports:

- `allowAllTools` (boolean)
- `allowedTools` (string array)
- `allowAllUrls` (optional boolean, defaults to `false`)

For the built-in SDK driver, the compiler MUST set `permissions.allowAllUrls`
only when `engine.args` explicitly passes the literal `--allow-all-urls` before
any `--` delimiter. The equals form (`--allow-all-urls=<value>`) MUST be rejected.
The config reader
MUST reject non-boolean values. The compiler MUST reject combining this opt-in
with `--deny-url` because the SDK handler does not evaluate per-URL rules.
The compiler MUST reject Actions expressions in the generated built-in SDK
sidecar arguments and tool configuration, including expressions from
`engine.agent`, `engine.args`, shell rules, and `max-tool-calls`, so runtime
values cannot alter the serialized JSON structure or introduce URL denials.
Bash permissions and the network allowlist do not grant this opt-in.

URL permission approval is not network enforcement. When AWF is enabled, its
network policy still blocks disallowed destinations even if the SDK approves
the request. Setting `sandbox.agent: false` disables the AWF agent firewall.
Without that firewall or another network control, this opt-in approves URL
requests without restricting their destination.

In scoped allowlist mode, `read` is treated as a configured permission and MUST be denied unless explicitly allowed.

### 5.2 Handler Resolution

The driver MUST always configure an `onPermissionRequest` handler when creating
an SDK session. The handler MUST consume the effective permission configuration
input and resolve as follows:

1. If `allowAllTools` is `true`, the driver MUST approve all permission requests.
2. If effective permission configuration is absent, the driver MUST treat the
   session as unrestricted and approve all permission requests.
3. If `allowedTools` is empty after normalization, the driver MUST treat the
   session as unrestricted and approve all permission requests.
4. Otherwise, the driver MUST enforce the scoped allow rules below.

### 5.3 Scoped Allow Rules

When scoped rules are active, the implementation MUST evaluate requests as follows:

- `read`: MUST be denied unless `allowedTools` contains `read`.
- `write`: MUST be approved only when `allowedTools` contains `write`.
- `url`: MUST be approved only when `allowAllUrls` is `true` or `allowedTools` contains `web_fetch`. MCP-only sessions MUST still reject `url` requests. Approval does not grant shell access, expose `web_fetch`, or override the AWF firewall.
- `custom-tool`: MUST be approved only when `allowedTools` contains the request tool name.
- `mcp`: MUST be approved when either:
  - `allowedTools` contains `<serverName>`, or
  - `allowedTools` contains `<serverName>(<toolName>)`.
- `shell`: In unrestricted mode, MUST be approved according to the unrestricted shell grant. In scoped mode, MUST be approved only after the request's complete `fullCommandText` has been validated as a string, parsed in restricted mode, and matched against the applicable shell rules. SDK command identifiers MUST NOT substitute for missing or invalid `fullCommandText`.
- Unknown kinds MUST be rejected.

### 5.4 Shell Rule Semantics

For scoped `shell(<rule>)` entries:

- The implementation MUST require `request.fullCommandText` to be a string.
- Missing, empty, or unparseable command text MUST be denied.
- The implementation MUST parse `fullCommandText` with the restricted parser before applying any exact, wildcard/prefix, or command-name match.
- Rules ending with `:*` MUST perform prefix matching against the parsed command or applicable segment.
- Rules without spaces SHOULD be treated as command-name matches.
- Rules containing spaces MUST be treated as exact full-command matches.
- All parsed executable segments in a pipeline MUST satisfy the applicable rule set.
- Active command substitutions, arithmetic expansions, process substitutions, malformed quoting, and here-documents MUST be denied.
- Ordinary pipelines, quoted or escaped literals, comments, parameter expansions, and here-strings MUST remain matchable when restricted parsing accepts them.
- Execution-sensitive leading assignments MUST be denied under ordinary command-name and prefix matching. This includes PATH-family variables, `BASH_*`, `ENV`, `IFS`, `LD_*`, `DYLD_*`, `GIT_*`, `NODE_OPTIONS`, Python/Perl/Ruby/Java loader variables, pager/editor variables, and related execution-sensitive variables.
- An execution-sensitive leading assignment MAY be authorized only when the exact assignment is explicitly included in the shell rule, including when an explicitly matching `:*` prefix rule includes that assignment.
- Exact multiword rules MUST match the complete request; wildcard assignment rules MUST include an executable and preserve quoted or escaped assignment bytes.
- Scoped shell matching MUST reject `printf -v` and `printf` invocations whose first option cannot be determined safely.
- Loop variables whose names are execution-sensitive variables MUST be treated as execution-sensitive assignments.
- Explicit unrestricted shell grants MUST retain unrestricted behavior and MUST NOT apply these scoped-parser restrictions.

### 5.5 Rejection Contract

On rejection, the handler MUST return a reject decision with feedback indicating that invocation is not allowed by workflow tool permissions.

### 5.6 Shell Search Guidance

GPT models see the built-in file search tool as `rg` and may also run `rg` in the
shell. When scoped shell rules are active and none allows `rg`, the built-in SDK
driver MUST append a system message telling the agent to use the built-in search
tool. The message MUST NOT change any permission decision. MCP-only sessions do
not receive it.

### 5.7 TypeScript Example (Non-Normative)

```ts
type PermissionConfig = {
  allowAllTools?: boolean;
  allowedTools?: string[];
};

export function canUseWriteTool(config: PermissionConfig): boolean {
  if (config.allowAllTools) return true;
  return (config.allowedTools ?? []).includes("write");
}
```

---

## 6. Logging Requirements

### 6.1 Log Channels

A conforming implementation MUST support:

- Driver logger output for runtime lifecycle events.
- Permission-denial diagnostics for policy rejections.

### 6.2 Required Lifecycle Logs

The driver logger MUST emit log entries for:

1. Connection attempt start
2. Client start confirmation
3. Session creation with session identifier
4. Prompt dispatch start
5. Completion summary (including output presence and duration)
6. Runtime error summary on failure

### 6.3 Permission-Denial Logs

When a permission request is denied, the implementation MUST:

1. Log a denial entry with a compact request summary.
2. Emit denial diagnostics to optional secondary loggers when configured.

### 6.4 Standalone Error Logs

In standalone mode, missing required environment variables or unreadable prompt input MUST be reported to standard error with a driver-specific prefix.

### 6.5 Structured Event Serialization Schema

All structured log entries emitted by a conforming implementation MUST conform to the following field schema. Implementations MUST include all required fields and MAY include additional fields.

#### 6.5.1 Lifecycle Event Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `event` | string | MUST | Event type identifier (e.g., `"connection.start"`, `"session.created"`, `"prompt.dispatched"`, `"session.completed"`, `"error"`) |
| `timestamp` | string (ISO 8601) | MUST | UTC timestamp of the event |
| `sessionId` | string | MUST when available | Session identifier assigned at session creation; MUST be omitted before session is established |
| `durationMs` | number | MUST for completion events | Elapsed time in milliseconds from prompt dispatch to completion |
| `hasOutput` | boolean | MUST for completion events | Indicates whether the session produced a non-empty output |
| `level` | string | MUST | Log severity level: one of `"info"`, `"warning"`, `"error"` |
| `message` | string | MUST | Human-readable description of the event |

#### 6.5.2 Policy-Denial Log Entry Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `event` | string | MUST | MUST be `"permission.denied"` |
| `timestamp` | string (ISO 8601) | MUST | UTC timestamp of the denial |
| `sessionId` | string | MUST | Session identifier in which the denial occurred |
| `requestKind` | string | MUST | Permission request kind: one of `"read"`, `"write"`, `"url"`, `"shell"`, `"mcp"`, `"custom-tool"` |
| `requestSummary` | string | MUST | Compact human-readable summary of the denied request (MUST NOT include secret values or raw token content) |
| `level` | string | MUST | MUST be `"warning"` or `"error"` |

---

## 7. Error Handling and Exit Behavior

### 7.1 Standalone Validation Failures

In standalone mode, the implementation MUST exit with a non-zero status when:

- Any required environment variable is missing
- Prompt file read fails
- Unhandled runtime exception occurs

### 7.2 Session Result Mapping

The session result object SHOULD include:

- Exit code
- Output text
- Output-presence indicator
- Duration in milliseconds

For failed sessions, the built-in driver returns exit code `80` when its SDK
permission callback recorded a workflow tool denial. This status is distinct
from model-verification failure (`79`). The harness uses the exit status, not
human-readable markers or JSON-shaped assistant output, to stop workflow-denial
retries, classify `permission_denied`, and emit `report_missing_tool`.
Repeated generic `permission denied`, `EACCES`, or `EPERM` text is diagnostic
only and does not trigger these decisions in either Copilot SDK or CLI mode;
without exit status `80`, normal retry rules apply. Permission-denial logs are
not authenticated control signals. Expected safe-outputs already produced
still suppress the terminal permission-denial verdict.

The built-in driver treats a main-session content-filter rejection as failure,
even when `sendAndWait` resolves normally. A rejection MUST be evidenced by either:

1. Copilot's synthesized `assistant.message` containing both `rte: true` and the
   exact runtime content-filter text; or
2. a top-level `session.error` whose `errorType` is `"query"` or `"sdk_driver"`
   and whose `message` begins exactly with `422 This content was flagged for
   possible cybersecurity risk.`.

A `session.error` nested under an agent or tool context, an error with another
`errorType`, a quoted occurrence, or unrelated text MUST NOT establish
main-session rejection. The rejection is retained as `assistant.refusal` in the
canonical session, not counted as task output, and cannot qualify for idle-timeout
success recovery. The harness stops retries, and an absent terminal safe output
is classified as `request_rejection`, not an intentional noop or task success.
Nested-agent refusals do not independently establish main-session rejection.

When the harness supplies an output limit for a model, the driver MUST pass it to the
SDK unchanged. For declared Copilot fallback models, the supplied limits MUST be capped
to the minimum known limit across all declared fallbacks; if any declared fallback has
no known limit, limits MUST be omitted for all models. Before the first prompt, the
built-in driver MUST record the limits of the selected main and sub-agent models through
the SDK session log as `output_token_limits: <provider>/<model>=<limit>`, separated by
commas. Models without a supplied limit are left out.

When the harness supplies a long-context price threshold for the session model, the
built-in driver MUST start background compaction at 80% of that threshold and block on it
at 95%. The SDK rejects a request above a model's prompt limit, so the driver MUST set
that limit to twice the threshold, not to the threshold itself. In such a session, sub-agents MUST use their own model's
threshold when one is supplied, and the driver MUST record the thresholds of the main and
sub-agent models through the SDK session log as
`compaction_ceilings: <provider>/<model>=<threshold>`, separated by commas.

Without a threshold for the session model, the SDK's compaction defaults MUST apply to the
whole session, including sub-agents whose model has one. The SDK takes one set of compaction
percentages per session, so lowering them for a sub-agent would also make the main model
compact far below its real limit.

A main-session model call that stops at the output-token cap also resolves
`sendAndWait` normally. The driver MUST treat the latest top-level call as
truncated when its `assistant.usage` reports a `length`, `max_tokens`, or
`max_output_tokens` finish reason, or when it reports no finish reason, no tool
call, empty response text, and at least 4,000 output tokens. The driver MUST log
`output_token_exhaustion` with the output-token count and finish reason, keep
exit code 0, and MUST NOT copy response text into the log. When no terminal safe
output follows, the conclusion MUST classify the run as
`output_token_exhaustion` rather than `missing_terminal_safe_output`.

When that truncated call has neither text nor a tool call, safe outputs are
configured, and no terminal safe output is recorded, the built-in driver MUST send
exactly one follow-up prompt in the same session, within the time left from the
original send timeout. Inline review comments alone are not terminal. The driver
MUST NOT send a follow-up for a nested-agent response or after a second truncated
response. It MUST record the attempt through the SDK session log as
`output_token_recovery: attempted`, and then `completed`, `truncated`, or `failed`,
so that the persisted native session carries it into the unified session. An
`attempted` record without an outcome means the session was disconnected first,
for example by the tool-denial guard. If the
follow-up request fails, the driver MUST keep exit code 0 so the harness does not
restart the run, except that tool-denial, model-verification, and content-filter
failures keep their own results.

### 7.3 Cleanup

The implementation MUST perform best-effort cleanup of event streams, session handles, and client handles regardless of success or failure.

### 7.4 Formal Model

The [TLA+ driver model](https://github.com/github/gh-aw/blob/main/specs/copilot-sdk-driver/CopilotSDKDriver.tla) and [TLC configuration](https://github.com/github/gh-aw/blob/main/specs/copilot-sdk-driver/CopilotSDKDriver.cfg) check one SDK session with a denial limit of two. The model checks startup and dispatch order, result classification from SDK observations, and cleanup attempts for resources acquired before success or failure. It abstracts connection and permission configuration into classified inputs; it does not verify token handling, policy matching, log strings, or actual cleanup success.

---

## 8. Compliance Testing

### 8.1 Test Suite Requirements

Implementations MUST provide automated tests for all Level 1 and Level 2 requirements.

#### 8.1.1 Configuration Tests

- **T-CSD-001**: Missing `GH_AW_PROMPT` fails with non-zero exit.
- **T-CSD-002**: Missing `COPILOT_SDK_URI` fails with non-zero exit.
- **T-CSD-003**: Missing `COPILOT_CONNECTION_TOKEN` fails with non-zero exit.
- **T-CSD-004**: The npm SDK client accepts the driver's options for an attached runtime, with no log level set. A driver that uses `COPILOT_SDK_LOG_LEVEL` for its own output falls back to `warning` on an invalid value.
- **T-CSD-005**: Unset `COPILOT_SDK_SEND_TIMEOUT_MS` falls back to default `600000`.
- **T-CSD-006**: Non-numeric or non-positive `COPILOT_SDK_SEND_TIMEOUT_MS` falls back to default `600000`.
- **T-CSD-007**: In SDK mode, harness and driver receive the same non-empty `COPILOT_CONNECTION_TOKEN`, and token values are not logged.
- **T-CSD-008**: Driver does not read, require, or error on absence of `GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, or `GH_TOKEN`.
- **T-CSD-009**: AWF-published `maxOutputTokens` values are reflected in provider model entries and passed unchanged through `sessionConfig.inference`.
- **T-CSD-010**: Declared Copilot fallback limits are capped to the minimum known limit; if any declared fallback is unknown, all output limits are cleared.
- **T-CSD-011**: With a price threshold for the session model, compaction starts at 80% and blocks at 95% of each supplied threshold, prompt limits stay above it, and the thresholds in use are recorded as `compaction_ceilings`. Without one for the session model, SDK defaults are unchanged, even when a sub-agent model has one.

#### 8.1.2 Permission Tests

- **T-CSD-101**: Absent `permissionConfig` defers to SDK default policy.
- **T-CSD-102**: `allowAllTools=true` approves all requests.
- **T-CSD-103**: Scoped allowlist denies `read` by default when `allowedTools` does not include `read`.
- **T-CSD-104**: Scoped allowlist approves `read` when `allowedTools` includes `read`.
- **T-CSD-105**: Scoped allowlist approves `write` only when `allowedTools` includes `write`.
- **T-CSD-106**: Exercise generated sidecar arguments and tool configuration through the built-in driver's SDK session permission callback: with shell access and no native `web_fetch`, literal `--allow-all-urls` approves `url` requests; omitting it denies them. Quoted values remain data; expressions reaching either JSON contract, the equals form, and conflicts with `--deny-url` are rejected. Existing native `web_fetch` grants still approve URLs. The opt-in does not approve forbidden shell commands or URL requests in MCP-only mode and does not override network controls.
- **T-CSD-107**: Scoped allowlist approves `custom-tool` only when `allowedTools` includes the requested tool name.
- **T-CSD-108**: Scoped allowlist approves `mcp` by server entry (`<serverName>`) and by server-tool entry (`<serverName>(<toolName>)`).
- **T-CSD-109**: Scoped allowlist enforces shell matching for `shell`, `shell(<rule>)`, and exact full-command entries.
- **T-CSD-110**: Unknown request kinds are rejected.
- **T-CSD-111**: Rejected requests include policy feedback and denial logs.
- **T-CSD-112**: Scoped shell requests require string-valued, non-empty `fullCommandText`; missing, empty, and unparseable text are rejected.
- **T-CSD-113**: Scoped shell matching parses complete command text in restricted mode before exact, wildcard/prefix, or command-name matching.
- **T-CSD-114**: Restricted shell parsing rejects command substitutions, arithmetic expansions, process substitutions, malformed quoting, and here-documents.
- **T-CSD-115**: Restricted shell parsing preserves ordinary pipelines, quoted/escaped literals, comments, parameter expansions, and here-strings.
- **T-CSD-116**: Scoped shell matching does not fall back to SDK command identifiers, while unrestricted shell grants remain unchanged.

#### 8.1.3 Logging Tests

- **T-CSD-201**: Lifecycle logs include connection, session, prompt, completion, and failure markers.
- **T-CSD-202**: Permission denial logs include compact request summary.
- **T-CSD-203**: Before the first prompt, selected main/sub-agent output limits are logged as `output_token_limits: <provider>/<model>=<limit>`; models without limits are omitted.

#### 8.1.4 Content-Filter Evidence Tests

- **T-CSD-301**: A top-level `session.error` with `errorType: "query"` and a message beginning exactly with `422 This content was flagged for possible cybersecurity risk.` establishes main-session content-filter rejection.
- **T-CSD-302**: The same top-level evidence with `errorType: "sdk_driver"` establishes rejection.
- **T-CSD-303**: Nested agent/tool errors, quoted messages, unrelated error types, non-matching prefixes, and null messages do not establish rejection.

#### 8.1.5 Content-Filter Retry and Outcome Tests

- **T-CSD-304**: A recognized main-session content-filter rejection stops retries after the first attempt, even when output or noop output exists.
- **T-CSD-305**: The recognized rejection preserves failure classification and maps an absent terminal safe output to `request_rejection`, rather than success.

#### 8.1.6 Output-Token Exhaustion Tests

- **T-CSD-306**: An empty, tool-less final main-session response at the output-token cap logs `output_token_exhaustion`; a final answer or tool call does not.
- **T-CSD-307**: An absent terminal safe output after that response is classified as `output_token_exhaustion`.
- **T-CSD-308**: An empty, tool-less truncated final response without a terminal safe output triggers exactly one same-session follow-up; a second truncated response or a failed follow-up triggers no other, and the attempt and outcome are recorded.
- **T-CSD-309**: No follow-up is sent when a terminal safe output is recorded, safe outputs are not configured, the response has text or a tool call, or only a nested agent was truncated.

### 8.2 Compliance Checklist

| Requirement                                   | Test ID              | Level | Status      |
| --------------------------------------------- | -------------------- | ----- | ----------- |
| Required standalone variables enforced        | T-CSD-001..003       | 1     | Required    |
| Connection token generation and propagation   | T-CSD-007            | 1     | Required    |
| Token isolation (no GitHub platform tokens)   | T-CSD-008            | 1     | Required    |
| Log-level and timeout fallback behavior       | T-CSD-004..006       | 1     | Required    |
| AWF output-limit reflection and SDK inference propagation | T-CSD-009 | 1     | Required    |
| Copilot fallback output-limit capping and fail-closed clearing | T-CSD-010 | 1     | Required    |
| Compaction before a long-context price threshold | T-CSD-011 | 1     | Required    |
| Default permission delegation                 | T-CSD-101            | 2     | Required    |
| Allow-all permission behavior                 | T-CSD-102            | 2     | Required    |
| Scoped `read` default-deny and explicit allow | T-CSD-103..104       | 2     | Required    |
| Scoped write/url/custom-tool enforcement      | T-CSD-105..107       | 2     | Required    |
| Scoped MCP/shell enforcement                  | T-CSD-108..109       | 2     | Required    |
| Scoped shell complete-text validation          | T-CSD-112..113       | 2     | Required    |
| Restricted shell construct handling            | T-CSD-114..115       | 2     | Required    |
| No identifier fallback and unrestricted mode  | T-CSD-116            | 2     | Required    |
| Unknown-kind rejection                        | T-CSD-110            | 2     | Required    |
| Permission denial diagnostics                 | T-CSD-111, T-CSD-202 | 2     | Required    |
| Main-session content-filter evidence          | T-CSD-301..303       | 1     | Required    |
| Content-filter retry and outcome behavior     | T-CSD-304..305       | 1     | Required    |
| Output-token exhaustion detection and outcome | T-CSD-306..307       | 1     | Required    |
| Output-token exhaustion recovery              | T-CSD-308..309       | 1     | Required    |
| Selected model output-limit session logging   | T-CSD-203            | 3     | Recommended |
| Lifecycle logging coverage                    | T-CSD-201            | 3     | Recommended |

---

## 9. Appendices

### Appendix A: Permission Rule Examples

- `shell` authorizes all shell requests.
- `shell(git:*)` authorizes shell commands whose identifier begins with `git`.
- `github(get_file_contents)` authorizes only one MCP tool on one MCP server.
- `github` authorizes all tools on the `github` MCP server.
- `web_fetch` authorizes URL requests.
- `engine.args: ["--allow-all-urls"]` approves SDK URL requests without exposing `web_fetch`. Shell permissions and the AWF firewall continue to apply independently.
- `write` authorizes file write requests.

### Appendix B: Error Conditions

| Condition                            | Required Behavior                           |
| ------------------------------------ | ------------------------------------------- |
| Missing required standalone variable | Log error and exit non-zero                 |
| Prompt file unreadable               | Log error and exit non-zero                 |
| Permission denied                    | Reject request and log denial summary       |
| Session runtime error                | Return failure result and log error summary |

### Appendix C: Security Considerations

#### Glossary

**Non-ephemeral events**: Events that persist beyond the lifetime of a single session or request and are written to durable storage (for example, audit logs, telemetry sinks, or artifact uploads). Ephemeral events, by contrast, exist only in process memory or transient I/O buffers and are discarded when the driver process exits.

#### Requirements

A conforming implementation SHOULD:

- Treat connection tokens as secrets and avoid logging raw token values.
- Apply least-privilege permission rules and avoid broad allow-all configurations unless operationally justified.
- Preserve auditable denial logs for policy and incident review.
- Restrict event persistence to non-ephemeral events and the explicit accounting,
  conversation-delta, and workflow lifecycle exceptions in Section 3.3; avoid
  writing other sensitive transient state to durable storage.
- Not attempt to read, fall back to, or check for platform authentication tokens (`GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, `GH_TOKEN`). These tokens are not present in the driver subprocess environment by design. Attempting to use them would fail silently or cause unexpected behavior.

---

## 10. References

### Normative References

- **[RFC 2119]** Key words for use in RFCs to Indicate Requirement Levels. https://www.ietf.org/rfc/rfc2119.txt

### Informative References

- **[Copilot SDK (npm)]** https://www.npmjs.com/package/@microsoft/copilot-sdk
- **[Copilot SDK Repository]** https://github.com/github/copilot-sdk
- **[Copilot SDK Driver Source]** `actions/setup/js/copilot_sdk_driver.cjs`
- **[Copilot Harness Source]** `actions/setup/js/copilot_harness.cjs`
- **[Environment Variables Reference]** [Environment Variables](/gh-aw/reference/environment-variables/)

---

<a id="sync-notes"></a>
## Sync Notes

The canonical gh-aw implementation for this specification is centered in:

- `actions/setup/js/copilot_sdk_driver.cjs`
- `actions/setup/js/copilot_sdk_session.cjs`
- `actions/setup/js/copilot_harness.cjs`
- `actions/setup/js/copilot_sdk_driver.test.cjs`

This specification MUST be revalidated whenever any of the following occurs:

1. The standalone environment-variable contract changes.
2. The permission-request handling or tool-denial guardrail semantics change.
3. Harness token propagation or secret-isolation behavior changes.
4. Restricted shell permission parsing or the requirement to authorize from complete `fullCommandText` changes.

---

<a id="change-log"></a>
## Change Log

### Version 2.7.0 (Draft Specification) — 2026-12-29

- Required compaction before a supplied long-context price threshold, without making it a hard prompt limit, and a session log record of the thresholds used.
- Added conformance test T-CSD-011 with matching compliance checklist coverage.

### Version 2.6.0 (Draft Specification) — 2026-12-29

- Required harness-supplied output limits to reach the SDK unchanged, cap declared Copilot fallbacks to the minimum known limit (or clear limits when any fallback is unknown), and record selected model limits through the SDK session log.
- Added conformance tests T-CSD-009, T-CSD-010, and T-CSD-203 with matching compliance checklist coverage.

### Version 2.5.0 (Draft Specification) — 2026-12-26

- Prohibited passing `observability.logLevel` to the npm SDK client, which rejects it for attached runtimes, and removed it from the example.
- Redefined `COPILOT_SDK_LOG_LEVEL` as a hint for the driver's own output, unused by the built-in driver, and revised T-CSD-004.
- Added shell search guidance: the built-in driver points agents to the built-in search tool where scoped shell rules do not allow `rg`.

### Version 2.4.0 (Draft Specification) — 2026-12-26

- Required one same-session follow-up when the final main-session response is empty at the output-token cap and no terminal safe output is recorded.
- Required the attempt and its outcome to be recorded through the SDK session log.
- Added conformance tests T-CSD-308..309 and a matching compliance checklist row.

### Version 2.3.0 (Draft Specification) — 2026-12-16

- Clarified the disabled-sandbox network boundary and the built-in session callback coverage for T-CSD-106.

### Version 2.2.0 (Draft Specification) — 2026-12-16

- Defined the built-in SDK URL opt-in, its JSON serialization and denial checks, and its separation from network enforcement.
- Revised T-CSD-106 to cover both generated contracts, independent permissions, and rejected configurations.

### Version 1.1.0 (Draft Specification) — 2026-12-01

- Updated scoped shell permission semantics to require string-valued complete `fullCommandText`.
- Required restricted parsing before exact, wildcard/prefix, and command-name matching.
- Denied missing, empty, malformed, or restricted-construct command text.
- Removed reliance on SDK command identifiers for scoped authorization.
- Preserved unrestricted shell behavior.
- Added conformance tests for restricted shell parsing and complete-text authorization.

### Version 2.0.0 (Draft Specification) — 2026-12-03

- Added mandatory denial of execution-sensitive leading assignments under ordinary scoped shell command-name and prefix matching.
- Allowed such assignments only when explicitly authorized by the exact shell rule, including an explicitly matching `:*` prefix.
- Applied the same protection to loop variables with execution-sensitive names.
- Extended `T-CSD-113`, `T-CSD-115`, and `T-CSD-116` coverage without changing unrestricted shell grants.

### Version 2.1.0 (Draft Specification) — 2026-12-07

- Added Section 7.2 requirements for detecting a truncated final top-level model call at the output-token cap from `assistant.usage` finish reason or empty, tool-less output of at least 4,000 tokens.
- Required an `output_token_exhaustion` log with output-token count and finish reason, without response text, while keeping exit code 0.
- Required the conclusion to classify an absent terminal safe output after that call as `output_token_exhaustion` instead of `missing_terminal_safe_output`.
- Added conformance tests T-CSD-306..307 and a matching compliance checklist row.

### Version 1.0.3 (Draft Specification) — 2026-11-13

- Clarified Section 7.2 to recognize top-level Copilot `session.error` events with `errorType` `"query"` or `"sdk_driver"` and the exact cybersecurity-risk 422 message prefix as main-session content-filter rejection evidence.
- Preserved exclusions for nested, quoted, unrelated, and non-matching errors.
- Added compliance coverage for rejection evidence, one-attempt retry behavior, and failure preservation.

### Version 1.0.2 (Draft Specification)

- Added token isolation policy to Section 3.4: harness MUST NOT propagate `GITHUB_TOKEN`, `COPILOT_GITHUB_TOKEN`, or `GH_TOKEN` to driver subprocesses.
- Expanded Section 4.2 to "Connection Token Requirement and Token Isolation Policy": drivers SHOULD NOT read platform authentication tokens; `COPILOT_CONNECTION_TOKEN` is the sole authentication token for driver use; absence of platform tokens MUST NOT be treated as an error.
- Added normative note to Section 4.1 table confirming platform authentication tokens are not available in the driver environment.
- Added compliance test T-CSD-008 for token isolation verification.
- Updated Appendix C (Security Considerations) with token isolation guidance.

### Version 1.0.1 (Draft Specification)

- Added normative connection-token flow requirements based on harness SDK mode behavior.
- Clarified that `COPILOT_CONNECTION_TOKEN` is harness-generated and required in the driver environment.
- Added compliance test coverage for token propagation and non-disclosure in logs.

### Version 1.0.0 (Draft Specification)

- Added initial formal specification for Copilot SDK driver behavior.
- Defined language-agnostic configuration and environment variable contract.
- Formalized permission checking semantics and deny behavior.
- Formalized required runtime and policy logging requirements.
