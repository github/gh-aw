# ADR-83113: Add `gh aw audit --cisa` Evidence Report for CISA Attestation

**Date:** 2026-12-02\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83113](https://github.com/github/gh-aw/pull/83113)\
**Related Issue:** None linked

## Context

Teams that use gh-aw for software delivery may need to complete the CISA Secure Software Development Attestation Form. gh-aw has no structured way to export workflow run evidence for that form.

The forces are:

- Section III of the form describes organizational practices (identity, supply chain, disclosure, incident response). A single workflow run can show only part of that, so some clauses cannot be observed from run data.
- The existing `gh aw audit` pipeline already downloads and caches run artifacts and derives firewall, MCP, detection-job, and provenance data. A second download path would duplicate that work.
- The default `audit` output must not change for existing users.
- The form must be signed by the CEO or a designee, or backed by a third-party assessment. A generated report must not read as an attestation.

## Decision

Add a `--cisa` flag to `gh aw audit <run-id-or-url>` rather than a separate top-level command. It runs the existing single-run audit pipeline and render a Markdown evidence report instead of the standard audit output. The report:

- Fills Section I and II from `--product`, `--product-version`, `--producer`, and `--contact`. Defaults are `owner/repo` and the run head SHA. Blank fields render as `_TBD_`.
- Lists each Section III clause (1a–1f, 2, 3, 4) with its related NIST SSDF tasks. Each clause gets one status for the audited run: `observed`, `not-observed`, or `unknown`, plus the evidence that supports it.
- Prints to stdout and saves `cisa.md` in the run output directory.
- Never states that a practice is met.

`--cisa` is limited to a single run. It rejects `--group`, `--json`, `--parse`, `--search`, `--models`, `--delivery`, `--adoption`, and job or step URLs. The Section I and II flags require `--cisa`. `CISAOptions` is threaded through `AuditOptions` and `auditRunConfig` because the pipeline rebuilds options.

## Alternatives Considered

*These alternatives are inferred from PR evidence. The author should confirm or replace them.*

- **Separate top-level `gh aw cisa` command.** This was implemented first and then removed. A flag on `audit` keeps the CLI surface smaller and makes clear that the report is a view of audit data.
- **Out-of-tree script over `gh aw audit --json`.** Each adopter would map JSON fields to the form. This avoids a CLI change, but every adopter would repeat the clause mapping and the evidence-only wording, and the mapping could drift from the audit data model.
- **Report clauses as met or not met.** This would give a checklist, but one run cannot establish organizational practices. The PR says the form still needs a CEO or designee signature or a 3PAO assessment, so the implementation uses run-scoped statuses.
- **Structured JSON section in `audit --json` only.** This would suit tooling, but the PR produces a Markdown document for human review against the form's sections.

## Consequences

**Positive**

- Reuses the single-run audit pipeline, so artifact download and caching are shared with `gh aw audit`.
- Default `audit` output is unchanged because `--cisa` is opt-in.
- Evidence-only wording and the `unknown` status reduce the risk that run data is read as a completed attestation.
- Each observed clause cites the firewall, MCP, detection-job, redaction, or code scanning data it used. Evidence must come from its own source: firewall counts from the firewall access log (not agent-log hints), threat detection only when a scan verdict exists, and code scanning only after a successful SARIF upload. Signals that do not evidence a practice (observed destinations, URL sanitization, head SHA, downloaded artifacts, output threat detection for clause 4) are listed as context and leave the clause `unknown`.

**Negative**

- Clauses 1c, 1d, 1e, 2, and 3 are always `unknown`. Clause 4(b), 4(c), and incident response also need evidence from outside the run.
- The clause-to-evidence mapping is a judgment call. The PR says it needs compliance review, and that review has not been recorded.
- Only Markdown output is provided. There is no JSON form of the report.
- `CISAOptions` adds a field to shared audit configuration, which other audit modes must ignore.
- Each run needs its own export, so a multi-run attestation requires several runs.

---

*Drafted by the Design Decision Gate from PR #83113 evidence (diff, PR body, and file list). The author should review, complete the Context with the compliance review outcome, and confirm the alternatives before merging.*
