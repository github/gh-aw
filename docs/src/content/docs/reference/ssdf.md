---
title: Secure Software Development Framework (SSDF)
description: How gh-aw features support NIST SP 800-218 SSDF v1.1 practices, what you still own, and how to configure an SSDF-aligned deployment.
---

The [NIST Secure Software Development Framework (SSDF) v1.1](https://csrc.nist.gov/pubs/sp/800/218/final)
(SP 800-218) is a set of secure development practices that many organizations
use to describe their software development life cycle. This page summarizes how
GitHub Agentic Workflows (gh-aw) fits into that framework when AI agents take
part in development.

For the full task-by-task mapping, conformance rules, and test IDs, see the
[SSDF Mapping Specification](/gh-aw/specs/ssdf-mapping-specification/).

> [!IMPORTANT]
> Using gh-aw does not by itself make an organization SSDF-conformant or satisfy
> an attestation such as the CISA Secure Software Development Attestation Form.
> gh-aw supplies controls and evidence for some tasks; your organization remains
> responsible for the rest.

## How coverage is classified

The SSDF has 42 tasks in four groups: Prepare the Organization (PO), Protect the
Software (PS), Produce Well-Secured Software (PW), and Respond to Vulnerabilities
(RV). The specification gives each task one class:

| Class | Meaning | Tasks |
|---|---|---|
| Enforced | gh-aw applies the control by default or by configuration; weakening it fails compilation, the run, or the write. | 8 |
| Supported | gh-aw has a feature you can use for the task, but does not require it. | 25 |
| Evidence | gh-aw produces records you can use to show the task was done. | 5 |
| Organizational | A process or people task with no gh-aw control. | 4 |

## What gh-aw enforces

These controls are on by default or locked by repository policy:

- **Secure toolchain (PO.3.2, PW.4.4)**: actions are pinned to commit SHAs through
  committed `actions-lock.json`, revoked or outdated compiler versions are blocked
  by `compat.json`, and AWF releases are verified by checksum. See
  [Releases and Versioning](/gh-aw/reference/releases/).
- **Isolated environments (PO.5.1)**: the agent job is read-only, runs inside the
  [sandbox](/gh-aw/reference/sandbox/) behind a [network allowlist](/gh-aw/reference/network/),
  and sees untrusted content only through [integrity filtering](/gh-aw/reference/integrity/).
- **Protected code (PS.1.1)**: writes go through [safe outputs](/gh-aw/reference/safe-outputs/),
  and changes to dependency manifests, CI configuration, and agent instructions
  require review through [protected files](/gh-aw/reference/threat-detection/#supply-chain-protection-protected-files).
- **Secure build settings (PW.6.1, PW.6.2)**: strict mode is on by default and can
  be locked with `"strict": true` in `aw.json`; built-in and optional
  [workflow linters](/gh-aw/reference/workflow-linters/) run at compile time.
- **Review before write (PW.7.2)**: every agentic patch passes
  [threat detection](/gh-aw/reference/threat-detection/) before it is applied.
- **Secure defaults (PW.9.1)**: minimal permissions, firewall on, threat detection
  on, and trigger roles limited to `admin`, `maintainer`, and `write`.

## What gh-aw supports and evidences

- **Policy and roles**: [Configuration Governance](/gh-aw/reference/governance/)
  sets defaults across enterprise, organization, and repository;
  [`on.roles`](/gh-aw/reference/triggers/) and manual approval gates restrict
  who can run workflows.
- **Security work by agents**: workflows can review code, triage alerts, draft
  security advisories, and propose fixes with
  [`create-code-scanning-alert`](/gh-aw/reference/safe-outputs/),
  `autofix-code-scanning-alert`, and `create-pull-request`.
- **Evidence**: [artifacts](/gh-aw/reference/artifacts/),
  [`gh aw audit` and `gh aw logs`](/gh-aw/reference/audit/), and
  [OpenTelemetry](/gh-aw/reference/open-telemetry/) record what each run did.
  [Human review patterns](/gh-aw/reference/compliance-patterns/) link proposals,
  assignments, and pull requests.

## Known gaps

The specification keeps a [gap register](/gh-aw/specs/ssdf-mapping-specification/#appendix-b-gap-register)
of SSDF outcomes that gh-aw does not fully cover. Highlights:

- No signed provenance or SBOM for lock files, agentic changes, or the agent toolchain.
- Tests and human review of every agentic pull request depend on CI and rulesets you configure.
- No organization-wide allowlist of engines, models, or MCP servers.
- Run evidence follows artifact retention and is not tamper-evident unless you export it.
- Training, management commitment, release archiving, and endpoint hardening stay with your organization.

## Configure an SSDF-aligned deployment

The specification defines three levels. Each includes the one before it.

| Level | What to do |
|---|---|
| 1. Baseline | Keep strict mode, the firewall, threat detection, and protected files on. Commit lock files and `actions-lock.json`. Do not use `on.roles: all` with `pull_request_target`. |
| 2. Governed | Set `"strict": true` in `aw.json`, run `gh aw compile --actionlint --zizmor --poutine` in CI, and require human approval of agentic pull requests with rulesets. |
| 3. Evidenced | Retain telemetry or artifacts for your evidence period, require [`safe-outputs.authorization`](/gh-aw/reference/governance/#safe-output-authorization) for writes, and review audit reports regularly. |

A Level 2 starting point:

```json title=".github/workflows/aw.json"
{ "strict": true }
```

```bash
gh aw compile --actionlint --zizmor --poutine
```

When you claim alignment, state the level, the repositories in scope, how you
handle the Organizational tasks, and how you address each open or partial gap.
See [Section 9](/gh-aw/specs/ssdf-mapping-specification/#9-ssdf-aligned-deployment-profile)
of the specification for the exact requirements.

## Learn More

- [SSDF Mapping Specification](/gh-aw/specs/ssdf-mapping-specification/)
- [Human Review and Compliance Patterns](/gh-aw/reference/compliance-patterns/)
- [Threat Detection](/gh-aw/reference/threat-detection/)
- [Configuration Governance](/gh-aw/reference/governance/)
- [NIST SP 800-218](https://csrc.nist.gov/pubs/sp/800/218/final)
