---
title: CISA Evidence Report Specification
spec: true
description: How the unified agent session is mined to populate the CISA Secure Software Development Attestation evidence report.
sidebar:
  order: 1367
---

# CISA Evidence Report Specification

**Version**: 0.1.0
**Status**: Draft Specification
**Feature Status**: Experimental
**Session file format**: 1

## 1. Introduction (Informative)

`gh aw audit <run> --cisa` renders evidence for one workflow run against the
CISA [Secure Software Development Attestation Form](https://www.cisa.gov/secure-software-attestation-form).
The [user reference](/gh-aw/reference/cisa/) describes the command. This
specification defines how the report is derived from the run's
[unified agent session](/gh-aw/specs/unified-agent-session-specification/)
(UAS), `usage/aw_session.jsonl`.

The report is evidence, not an attestation. It never states that a practice is
met. A CEO or designee signs the form, or a 3PAO assesses it, using this report
as one input.

```text
usage/aw_session.jsonl
        |
  header + coverage check        (Section 3)
        |
  event selection by type,       (Section 4)
  component and phase
        |
  +-----------+-------------+
  |           |             |
Sections I/II  Section III   Limitations
provenance     clause status (Section 7)
(Section 5)    (Section 6)
        |
  sanitized Markdown (Section 8)
```

The key words MUST, MUST NOT, SHOULD, SHOULD NOT, and MAY have the meanings
defined by [RFC 2119](https://www.ietf.org/rfc/rfc2119).

### 1.1 Terminology

| Term | Meaning |
| --- | --- |
| Session | The ordered event array in `usage/aw_session.jsonl`, as defined by the UAS specification. |
| Qualifying event | An event whose `type`, `provenance.component`, `provenance.phase`, and payload satisfy a clause rule in Section 6. |
| Context signal | A session fact related to a clause that is listed in the report but MUST NOT change its status. |
| Present component | A component listed in `session.collection.data.sources`, even with zero events. |
| Absent component | A component listed in `session.collection.data.absentComponents`, or not listed in `sources` when no `session.collection` event exists. |

### 1.2 Status values

| Status | Meaning |
| --- | --- |
| `observed` | At least one qualifying event exists. |
| `not-observed` | Every source the clause depends on is present, and none produced a qualifying event. |
| `unknown` | The clause cannot be decided from the session: a required source is absent, the evidence is ambiguous, or the clause is outside run evidence. |

## 2. Conformance (Normative)

**T-CISA-001 — Single evidence source.** A conforming report generator MUST
derive every Section III status solely from the run's session. It MUST NOT
read raw run artifacts (firewall logs, gateway logs, detection files, safe-output
manifests, or `aw_info.json`), call the GitHub API, or infer evidence from
filenames to decide a status.

**T-CISA-002 — Determinism.** Identical session bytes and identical CLI flags
MUST produce byte-identical report Markdown, apart from the generation timestamp.
Generation MUST NOT access the network, spawn processes, or read environment
variables to decide content.

**T-CISA-003 — No attestation.** The report MUST NOT use the words "met",
"compliant", "attested", or equivalent claims for any clause. It MUST include
the statement that the form requires a signature or a 3PAO assessment.

**T-CISA-004 — Reader conformance.** The generator is a UAS reader (class R).
It MUST satisfy the UAS reader rules for headers, provenance scoping, and
absence (T-UAS-005, T-UAS-062, T-UAS-063, T-UAS-064).

## 3. Locating and Validating the Session (Normative)

**T-CISA-010 — Location.** The generator MUST look for the session at
`<run-dir>/usage/aw_session.jsonl`, then `<run-dir>/aw_session.jsonl`. It MUST
reject a symbolic link at either the `usage` directory or the file.

**T-CISA-011 — Header.** The first nonblank record MUST be a `session.format`
event from component `collector` with `data.version` equal to `1`. A missing,
invalid, or unsupported header MUST NOT be treated as version 1.

**T-CISA-012 — Unavailable session.** When the session is missing, rejected, or
has an invalid header, the generator MUST still render the report. It MUST:

- mark every Section III clause `unknown`;
- add a limitation naming the cause (`no unified session`,
  `unsupported session format`, or `unsafe session path`);
- fill Sections I and II from CLI flags only, rendering other fields as `_TBD_`.

It MUST NOT fall back to raw artifacts (T-CISA-001).

**T-CISA-013 — Tolerant records.** Records longer than the reader's line bound,
and malformed records after the header, MUST be skipped with one warning each.
Each skipped record MUST be counted in a limitation. Adjacent valid records
MUST remain usable.

**T-CISA-014 — Coverage.** The generator MUST read the last `session.collection`
event from component `collector`. A component counts as present when it is
listed in `data.sources`, even with zero events. A component counts as absent
when it is listed in `data.absentComponents`.

When no `session.collection` event exists:

- a component counts as present only if at least one of its events appears;
- every clause that would otherwise be `not-observed` MUST be `unknown`.

A nonzero `data.warnings` count MUST be reported as a limitation.

## 4. Event Selection (Normative)

**T-CISA-020 — Allowlisted event types.** The generator MUST read only the
event types in the table below. All other events, including `prompt.*`,
`assistant.*`, `user.message`, tool inputs and outputs, and `otel.*`, MUST be
ignored.

| Event type | Required `provenance.component` | Used for |
| --- | --- | --- |
| `session.format` | `collector` | Header (Section 3) |
| `session.collection` | `collector` | Coverage (Section 3) |
| `workflow.info` | `workflow` | Sections I/II provenance; clause 2 and 3 context |
| `workflow.job_result` | `workflow` | Clauses 1f and 4 |
| `firewall.http_access` | `firewall` | Clauses 1a, 1b, 1d (context), 1f |
| `mcp.tool_call`, `mcp.rpc.request` | `mcp` | Clause 1b |
| `mcp.configuration` | `mcp` | Clause 1d (context) |
| `mcp.guard.blocked`, `mcp.difc.filtered` | `mcp` | Clause 1f (context) |
| `detection.result` | `detection` | Clause 1f |
| `safe_output.execution` | `safe_output` | Clause 4 (context) |
| `plugin.installation` | any | Clause 2 (context) |

**T-CISA-021 — Phase scoping.** Status counts for clauses 1a, 1b, and 1f
(firewall part) MUST use only events with `provenance.phase` equal to `agent`.
Events from phase `detection` MAY be listed as context. They MUST NOT be
added to agent counts.

**T-CISA-022 — No summing across sources.** Consistent with T-UAS-062, the
generator MUST NOT add counts from distinct components or phases into one
total. Each count in the report MUST name its source event type and phase.

**T-CISA-023 — Firewall decision.** A `firewall.http_access` event is
**allowed** when `data.status` is 200, 206, or 304, or when `data.decision`
contains `TCP_TUNNEL`, `TCP_HIT`, or `TCP_MISS`. Every other event, including
one with no status or decision, is **blocked**. The status check applies before
the decision check. Events without `data.host` count toward totals but MUST NOT
be listed as destinations.

**T-CISA-024 — MCP tool use.** A server has **tool use** when it has at least
one of:

- an `mcp.tool_call` event with a nonempty `data.toolName`;
- an `mcp.rpc.request` event with `data.method` equal to `tools/call`.

The server name is `data.serverName`. Discovery traffic (`initialize`,
`tools/list`, `ping`, notifications) MUST NOT count as tool use.

**T-CISA-025 — Detection verdict.** A `detection.result` event **has a verdict**
when at least one of `promptInjection`, `secretLeak`, or `maliciousPatch` is a
boolean. Its reason MUST NOT be `detection_skipped`. A verdict with any flag
`true` is a **threat-found** verdict. It still has a verdict. When several
`detection.result` events disagree, the generator MUST treat detection as
ambiguous and use status `unknown` for the detection part of clause 1f.

**T-CISA-026 — Job results.** `workflow.job_result` records cover only the
conclusion job's direct dependencies (UAS Section 4.7). Absence of a job ID
among present job results means the job did not run as a dependency of
conclusion. Absence of all job results means the job outcome is unknown.

## 5. Sections I and II: Provenance (Normative)

**T-CISA-030 — Source precedence.** For each field, CLI flags take precedence
over the session. The session takes precedence over defaults. Missing values
MUST render as `_TBD_`, never as an inferred value.

| Report field | CLI flag | Session source (`workflow.info.data`) |
| --- | --- | --- |
| Producer | `--producer` | `repository` owner |
| Product | `--product` | `repository` |
| Product version | `--product-version` | `sha` |
| Contact | `--contact` | none |
| Workflow file | none | `workflowId`, else `workflowRef` |
| Caller workflow reference | none | `callerWorkflowRef`, shown only when it differs from the workflow file |
| Run | none | `serverUrl`, `repository`, `runId`, `runAttempt` |
| Commit | none | `sha`, `ref` |
| Toolchain | none | `cliVersion`, `awfVersion`, `mcpgVersion`, `engineId`, `agentVersion` |

**T-CISA-031 — Audited run identity.** `repository`, `workflowId`, and `sha`
identify the audited run. `workflow.info.awContext` and `episode` describe the
caller. They MUST NOT supply Product, Workflow file, or Commit.

**T-CISA-032 — Multiple workflow.info events.** The generator MUST prefer the
event with `provenance.phase` equal to `agent`, then the last event in session
order. A disagreement in `repository`, `runId`, or `sha` between events MUST
appear as a limitation.

**T-CISA-033 — Run link.** A run link MUST be built only when `serverUrl` is an
`http` or `https` origin and both `repository` and `runId` are present.
Otherwise the run is rendered as plain text.

## 6. Section III: Clause Mapping (Normative)

Each clause lists its form text, related NIST SSDF tasks, status, evidence
(qualifying events with counts), and context signals.

**T-CISA-040 — Clause rules.** Statuses MUST follow this table. "Agent
firewall" means `firewall.http_access` events in phase `agent`.

| Clause | `observed` when | `not-observed` when | Otherwise | Context signals (never change status) |
| --- | --- | --- | --- | --- |
| 1a Separating build environments | At least one agent firewall event | `firewall` present with zero agent firewall events | `unknown` | Allowed and blocked counts; detection-phase firewall counts |
| 1b Logging and auditing trust relationships | A server with tool use (T-CISA-024), or at least one agent firewall event | `mcp` and `firewall` both present, with neither | `unknown` | MCP servers with discovery-only traffic; configured servers from `mcp.configuration` |
| 1c Multi-factor authentication | never | never | always `unknown` | none (MFA is outside run evidence) |
| 1d Minimizing risky products | never | never | always `unknown` | Distinct allowed hosts, labelled "observed destinations, not the configured allowlist"; configured MCP servers and tool filters |
| 1e Encrypting sensitive data | never | never | always `unknown` | none: the session has no sanitization or encryption vocabulary |
| 1f Defensive monitoring | A detection verdict (T-CISA-025), including threat-found, or at least one blocked agent firewall event | Job results present without a `detection` job, and `firewall` present with zero blocked agent firewall events | `unknown` | Detection job result without a verdict; `detection_skipped`; `mcp.guard.blocked` and `mcp.difc.filtered` counts |
| 2 Trusted source code supply chain | never | never | always `unknown` | `plugin.installation` pinned references; toolchain versions |
| 3 Maintaining provenance | never | never | always `unknown` | `sha`, `ref`, `workflowId`, run identity |
| 4 Automated vulnerability checks | `workflow.job_result` with `jobId` `upload_code_scanning_sarif` and `result` `success` | Job results present, no `upload_code_scanning_sarif` job, and no `safe_output.execution` with `type` `create_code_scanning_alert` | `unknown` | `create_code_scanning_alert` executions and their status; upload job result when not `success` |

**T-CISA-041 — Threat-found verdicts.** A threat-found detection verdict is
still evidence that defensive monitoring ran. It MUST yield `observed` for 1f,
and the evidence line MUST state that threats were reported.

**T-CISA-042 — Successful job is not a clean verdict.** A `detection` job with
`result: success` but no verdict MUST NOT yield `observed` (UAS: "readers MUST
NOT equate a successful job with a clean verdict").

**T-CISA-043 — Generated SARIF is not an upload.** A successful
`safe_output.execution` of `create_code_scanning_alert` only shows that SARIF
was produced. It MUST be listed as context and MUST NOT yield `observed` for
clause 4.

**T-CISA-044 — Ordering.** Clauses MUST render in the order 1a, 1b, 1c, 1d,
1e, 1f, 2, 3, 4. Evidence and context lines MUST be sorted deterministically,
by count descending then name ascending.

## 7. Limitations (Normative)

**T-CISA-050 — Required limitations.** The report MUST list, when applicable:

- each absent component that a clause depends on (`firewall`, `mcp`,
  `workflow`, `detection`, `safe_output`);
- the reasons in T-CISA-012, the skipped-record count from T-CISA-013, and the
  warning count from T-CISA-014;
- disagreements from T-CISA-025 and T-CISA-032;
- that MFA, least-privilege policy, encryption, and supply-chain controls are
  outside run evidence.

## 8. Rendering and Safety (Normative)

**T-CISA-060 — Sanitized text.** Every session-derived string (host, server,
tool, job, repository, ref, version, and warning text) MUST be escaped for
Markdown and HTML before rendering. Line breaks MUST be collapsed.

**T-CISA-061 — Links.** Links MUST use only `http` or `https` URLs. All other
schemes MUST render as plain text.

**T-CISA-062 — Minimal disclosure.** The report MUST NOT include prompt text,
agent messages, tool arguments or results, detector reasons, or safe-output
bodies. Destinations and server names MAY be listed. Host lists SHOULD be
capped, with the remainder reported as a count.

## 9. Compliance Testing (Normative)

**T-CISA-070 — Fixture coverage.** Tests MUST use synthetic sessions and
cover at least:

| Case | Expected |
| --- | --- |
| Missing session file | All clauses `unknown`; limitation `no unified session` |
| Header version 2 | All clauses `unknown`; limitation `unsupported session format` |
| Firewall source present, empty | 1a `not-observed` |
| Firewall source absent | 1a `unknown` |
| Detection-phase firewall events only | 1a not `observed`; detection counts as context |
| MCP discovery traffic only | 1b not `observed` from MCP |
| Detection job `success`, no verdict flags | 1f not `observed` from detection |
| Verdict with `secretLeak: true` | 1f `observed`, threat reported |
| `create_code_scanning_alert` success, upload job `failure` | 4 `unknown`; both listed as context |
| Upload job `success` | 4 `observed` |
| No `session.collection` event | No `not-observed` statuses |
| Markdown or HTML in host, server, and job names | Escaped output; no raw tags or links |
| `workflow.info.callerWorkflowRef` differs from `workflowId` | Both rendered, labelled separately |

## 10. Implementation Status (Informative)

The first implementation (PR #83113) builds the report from the audit
pipeline's in-memory analyses. These are read from raw artifacts: the firewall
log (`analyzeFirewallLogs`), gateway statistics, detection files
(`readThreatDetectionEvidence`, `usage/detection/execution.json`), and the
Actions jobs API. Its status rules match Section 6. Its evidence sources do not
yet match T-CISA-001. Migration:

1. Add a `cisa_session.go` reader that reuses the header and line-bound helpers
   in `pkg/cli/audit_threat_detection_session.go` and
   `findUnifiedSessionPath` in `pkg/cli/token_usage_unified.go`.
2. Replace `CISARunEvidence` and `collectCISARunEvidence` with a session digest
   that has per-component coverage, agent firewall counts, MCP tool-use
   servers, the detection verdict, job results, and `workflow.info`.
3. Take Sections I/II provenance from `workflow.info` instead of `AwContext`
   and the run API. This also fixes Product defaulting to the caller's
   repository.
4. Remove the raw-artifact fallbacks, and add the T-CISA-070 fixtures.

## 11. References

- [Unified Agent Session Specification](/gh-aw/specs/unified-agent-session-specification/)
- [CISA evidence report reference](/gh-aw/reference/cisa/)
- [CISA Secure Software Development Attestation Form](https://www.cisa.gov/secure-software-attestation-form)
- [NIST SP 800-218, Secure Software Development Framework](https://csrc.nist.gov/pubs/sp/800/218/final)

## 12. Change Log

### Version 0.1.0 - Draft (2026-12-01)

- Initial specification: UAS as the single evidence source, coverage-based
  `not-observed`, clause mapping, provenance, limitations, and test fixtures.
