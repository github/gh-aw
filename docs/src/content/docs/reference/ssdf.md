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
> gh-aw supplies controls and evidence for some tasks. Your organization remains
> responsible for meeting each task, including those gh-aw helps with.

## How coverage is classified

The SSDF has 42 tasks in four groups: Prepare the Organization (PO), Protect the
Software (PS), Produce Well-Secured Software (PW), and Respond to Vulnerabilities
(RV). The specification gives each task one class:

| Class | Meaning | Tasks |
|---|---|---|
| Enforced | gh-aw applies a control by default or by configuration. A violation can block compilation, a run, or a write. | 8 |
| Supported | gh-aw has a feature you can use for the task, but does not require it. | 25 |
| Evidence | gh-aw produces records you can use to show the task was done. | 5 |
| Organizational | A process or people task with no gh-aw control. | 4 |

## What gh-aw enforces

The mapping classifies the following tasks as **Enforced**. That classification
applies to the gh-aw control, not the entire SSDF task.

- **Secure toolchain (PO.3.2, PW.4.4)**: the compiler pins actions to commit
  SHAs and caches those pins in `actions-lock.json`. At runtime, `compat.json`
  blocks workflows compiled with a revoked version or one below the minimum.
  The firewall installer verifies release downloads against a pinned checksum manifest. See
  [Releases and Versioning](/gh-aw/reference/releases/).
- **Isolated environments (PO.5.1)**: the agent can edit its checkout, but
  its repository token is read-only by default. The [sandbox](/gh-aw/reference/sandbox/)
  restricts network access through an [allowlist](/gh-aw/reference/network/).
  [Integrity filtering](/gh-aw/reference/integrity/) limits which GitHub content
  the agent can read through configured tools; it does not cover every input.
- **Protected code (PS.1.1)**: separate jobs apply repository writes declared
  through [safe outputs](/gh-aw/reference/safe-outputs/). By default, creating
  a pull request that changes [protected files](/gh-aw/reference/safe-outputs-pull-requests/#protected-files)
  triggers a changes-requested review. Use branch protection or rulesets to
  require approval before merge.
- **Secure build settings (PW.6.1, PW.6.2)**: strict mode is on by default and can
  be locked with `"strict": true` in `aw.json`. The compiler runs built-in
  [workflow linters](/gh-aw/reference/workflow-linters/); additional scanners are opt-in.
- **Review before write (PW.7.2)**: [threat detection](/gh-aw/reference/threat-detection/)
  runs by default before safe outputs are applied. In the default warning mode,
  a finding can flag a proposed pull request without preventing its creation.
  Set `safe-outputs.threat-detection.continue-on-error: false` to block safe
  outputs when detection finds a threat or fails.
- **Secure defaults (PW.9.1)**: the agent has minimal permissions, the firewall
  is enabled, and triggers that check repository roles allow `admin`, `maintainer`,
  and `write` by default.

## Supported tasks and available evidence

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

- gh-aw does not sign provenance for lock files or agent-proposed changes, or
  generate a software bill of materials (SBOM) for the agent toolchain.
- Tests and human review of every agentic pull request depend on CI and rulesets you configure.
- No organization-wide allowlist of engines, models, or MCP servers.
- Run artifacts expire under your retention policy. Exporting evidence does not
  by itself protect it from tampering.
- Training, management commitment, release archiving, and endpoint hardening stay with your organization.

## Configure an SSDF-aligned deployment

The specification defines three levels. Each includes the one before it.

| Level | What to do |
|---|---|
| 1. Baseline | Keep strict mode and the firewall on. Keep threat detection on for write-capable safe outputs and protected-file checks on for pull request creation and branch pushes. Commit workflow lock files and `actions-lock.json`. Do not grant the agent write permissions beyond those the compiler adds. Do not use `on.roles: all` with `pull_request_target`. |
| 2. Governed | Set `"strict": true` in `aw.json`. Run the scanners shown below in CI and block on new error-severity findings. Require human approval before merging agent-created pull requests through branch protection or rulesets. |
| 3. Evidenced | Export OpenTelemetry traces or retain run artifacts for your evidence retention period. Configure [`safe-outputs.authorization`](/gh-aw/reference/governance/#safe-output-authorization) for workflows that write to repositories. Review audit or log reports at a documented interval. |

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
