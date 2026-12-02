---
title: CISA evidence report
description: Export evidence from a workflow run, mapped to the CISA Secure Software Development Attestation Form.
sidebar:
  order: 299
---

`gh aw audit RUN --cisa` exports a Markdown evidence report for one workflow run. The report follows the sections of the [CISA Secure Software Development Attestation Form](https://www.cisa.gov/secure-software-attestation-form) (v1.0, OMB 1670-0052) and maps each Section III clause to its related [NIST SSDF](https://csrc.nist.gov/pubs/sp/800/218/final) tasks.

```bash wrap
gh aw audit 1234567890 --repo owner/repo --cisa --producer "Example Corp" --product-version 2.3.0
```

The run is audited as usual (artifacts are downloaded and cached). The Markdown is printed to stdout and saved as `cisa.md` in the run's output directory (`.github/aw/logs/run-<id>/` by default).

:::caution[Evidence, not attestation]
The report never states that a practice is met. The form must be signed by the CEO or a designee who can bind the company, or be backed by an assessment from an approved third-party assessor organization (3PAO). Use the report as supporting evidence for that review.
:::

## Options

| Flag | Default | Description |
|------|---------|-------------|
| `--cisa` | off | Required; render this report instead of the audit report |
| `--producer <name>` | blank | Company name in Section II |
| `--contact <text>` | blank | Primary contact in Section II |
| `--product <name>` | `owner/repo` | Product name in Section I |
| `--product-version <v>` | run head SHA | Product version in Section I |
| `--repo/-r <owner/repo>` | current repository | Repository when the argument is a run ID |
| `-o, --output <dir>` | `.github/aw/logs` | Directory for downloaded artifacts and `cisa.md` |

Blank fields render as `_TBD_`. The Section I and II flags require `--cisa`, and `--cisa` requires a single run without `--group`, `--json`, `--parse`, `--search`, `--models`, `--delivery`, or `--adoption`. Job and step URLs are rejected.

## Evidence status

Each clause has one status, scoped to the audited run:

| Status | Meaning |
|--------|---------|
| `observed` | The run contains supporting evidence, listed under the clause. |
| `not-observed` | The relevant data was collected but contained no supporting signal. |
| `unknown` | The practice cannot be observed from a single run. |

## Clause mapping

| Clause | Run evidence used |
|--------|-------------------|
| 1a Separated build environments | `observed` from firewall access log request counts or network policy; agent-log blocked-domain hints are context only |
| 1b Logged and audited trust relationships | `observed` from MCP gateway tool calls or firewall access logs; discovery-only MCP traffic and downloaded artifacts do not count |
| 1c Multi-factor authentication | Always `unknown`; organization identity settings |
| 1d Minimized risky products | Always `unknown`; observed destinations and MCP servers are context only |
| 1e Protected sensitive data | Always `unknown`; URL sanitization of agent output is context only, not encryption |
| 1f Defensive monitoring | `observed` when threat detection produced a scan verdict (including one that found threats) or the firewall access log shows blocked requests; a detection job that failed, was cancelled, or deferred before scanning does not count |
| 2 Trusted source supply chain | Always `unknown`; use Dependabot, dependency review, or an SBOM |
| 3 Provenance | Always `unknown`; head SHA, run URL, audited workflow file, and caller workflow reference are context only |
| 4 Vulnerability checks | `observed` only when a code scanning safe output was uploaded by a successful `upload_code_scanning_sarif` job; threat detection is context only |

Context lines identify run signals that relate to a clause but do not evidence the practice. Clauses 1c and 2, clause 4(b) remediation policy, 4(c) vulnerability disclosure, and incident response all require organizational evidence that is outside the run.

The [CISA Evidence Report Specification](/gh-aw/specs/cisa-evidence-report-specification/) defines how these statuses are mined from the run's unified agent session.
