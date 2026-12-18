---
title: Compile-Time Responsible AI Assessment Specification
spec: true
description: Requirements for the advisory Responsible AI assessment in workflow SBOMs.
sidebar:
  order: 1372
---

# Compile-Time Responsible AI Assessment Specification

**Version:** 0.1.0
**Publication date:** 2026-12-17
**Status:** Draft Specification
**Feature status:** Experimental
**Report schema:** 1

The key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY**
are to be interpreted as described in
[RFC 2119](https://www.ietf.org/rfc/rfc2119).

## 1. Purpose and scope

The optional compile-time Responsible AI (RAI) assessment reports selected
configuration signals and review gaps for a compiled agentic workflow. It maps
those observations to selected goals in the
[Microsoft Responsible AI Standard v2](https://go.microsoft.com/fwlink/?linkid=2311742).
The assessment is a prompt for further review, not a determination that a
workflow or system conforms to the Standard.

The compiler MUST assess only the resolved workflow configuration and the
generated workflow YAML available in the current compilation. It MUST NOT
represent configuration as evidence of runtime outcomes, organizational
processes, effective oversight, legal compliance, or Standard certification.
The assessment does not replace a risk assessment, impact assessment, privacy
review, accessibility evaluation, or human review.

The first version covers selected goals across all six Standard principles:
accountability, transparency, fairness, inclusiveness, reliability and safety,
and privacy and security. It is not an exhaustive mapping of the Standard.
Findings identify their specific principle and goal; the report MUST NOT imply
that unlisted goals were evaluated.

## 2. Invocation and compilation behavior

The compiler MUST generate an assessment as part of `gh aw compile --sbom`
when it emits a companion for a successfully compiled workflow with resolved
workflow data. There is no separate assessment flag or report in terminal
output or compile JSON. Compiling without `--sbom` MUST NOT generate a
standalone report. `--no-emit` and `--read-only` MUST NOT write a companion or
modify the lock to record an assessment.

The compiler MUST preserve the assessment in SBOM lock metadata so the
companion can be reproduced from the exact historical lock. The added metadata
MUST NOT change the executable workflow or its compile-time validation
criteria. Failure to generate or validate the assessment MUST be reported as
an SBOM error, not represented as a successful assessment.

## 3. Report contract

The `assessment` object in the SBOM's `gh-aw:rai-assessment` record MUST contain:

| Field | Requirement |
|---|---|
| `standard` | Standard name, currently `Microsoft Responsible AI Standard v2`. |
| `standard_url` | Stable reference to the Standard. |
| `scope` | Scope statement, currently `resolved workflow configuration only`. |
| `disclaimer` | Explicit statement that the report is advisory and not an assessment, legal opinion, or certification. |
| `findings` | Ordered array of goal-level findings. |

Each finding MUST contain a stable `id`, `principle`, Standard `goal`,
`status`, `evidence` array, `limitations`, and actionable `next_step`.
Findings MUST be emitted in stable order for identical resolved configuration.
The SBOM root component identifies the compiled lock and binds it by SHA-256.
The digest MUST identify the exact lock bytes after all postprocessing,
including the assessment metadata. The assessment MUST NOT duplicate the
digest or include a digest of a pre-metadata intermediate.

## 4. Finding semantics

Version 1 defines two statuses:

* `present` means the compiler observed the exact configuration signal named by
  the finding. It MUST NOT mean that the relevant control is effective,
  correctly operated, or sufficient to satisfy a Standard goal.
* `needs_review` means the compiler cannot establish the goal from available
  configuration evidence, or that human or runtime evidence is required.

The report MUST NOT produce an overall compliance status, pass/fail decision,
score, ranking, or percentage. Absence of a detected configuration signal MUST
NOT be described as proof that an organization or deployment lacks the
corresponding control. Findings MUST state the evidence boundary and relevant
limitations explicitly.

In report version 1, all findings use `needs_review` except the accountability
human-oversight finding. That finding MAY use `present` only when the resolved
workflow configures `on.manual-approval`; otherwise it MUST use
`needs_review`. Even when `present`, the report MUST state that compilation
cannot verify the environment's protection rules, reviewers, wait timers, or
effective oversight.

Configuration evidence MUST be phrased as observations, not conclusions. For
example, a declared network policy or sandbox is evidence that the declaration
exists, not evidence that all data flows are private or secure. A workflow
intent is not evidence that the workflow is fit for purpose. Configured safe
outputs are not proof that every publication path discloses AI-generated
content.

## 5. Evidence and limits

The assessment MUST be deterministic for identical resolved configuration and
generated YAML. It MUST NOT make model calls, execute the workflow, run
external evaluations, inspect deployment or repository environment settings,
or infer facts from unobserved data. It MUST NOT make a network request solely
to create the report.

Evidence MUST be traceable to compiler-visible configuration or to an explicit
statement that the compiler cannot verify the claim. Each finding MUST include
limitations where the observable signal could be mistaken for proof of the
goal, and a next step that identifies an appropriate human or runtime review.

The assessment MUST distinguish static presence from effectiveness. In
particular, compile-time configuration alone cannot establish stakeholder
impact, fairness across populations, accessibility, runtime reliability and
safety, provider data handling, or human comprehension and oversight.

## 6. Versioning and compatibility

The `version` field identifies the report schema and semantics, not the compiler
version or Standard revision. A change to field meanings, status semantics,
finding identity, or the set of evaluated goals MUST increment the report
version when it could change how a consumer interprets an existing field.
Additive optional fields MAY be introduced without changing the version.

Readers MUST accept earlier SBOMs with no RAI record or a posture-only record.
Historical SBOM regeneration MUST NOT infer missing findings from current
configuration or compiler defaults.

## 7. Artifact records

For a compiled workflow with resolved data, the CycloneDX SBOM's
`metadata.properties` MUST include `gh-aw:rai-assessment`. The property value
is JSON text containing the shared RAI record with `phase: "compile_assessment"`
and the `assessment` object. The record's `version` is independent of
CycloneDX and ACS versions. AGBOM records use `phase: "runtime_posture"` and
MUST NOT include the `assessment` object; the link to the exact SBOM identifies
the compile-time evidence separately.

The shared record contains `safe_outputs`, `threat_detection`, and `sandbox`.
Each control and setting uses one of four states:

| State | Meaning |
|---|---|
| `resolved` | The value is established; a setting includes `value`. |
| `unresolved` | The value depends on runtime information or cannot be established; omit `value`. |
| `disabled` | The control is applicable and explicitly disabled or absent. |
| `not_applicable` | The control does not apply to this workflow. |

Safe-output records list enabled output types and their staging mode (`staged`
or `direct`). Staging describes routing only: it does not indicate approval,
promotion, or execution, and safe-output result events are not posture. Threat
detection mode and detector reference describe configuration; detector
findings remain separate runtime evidence. Sandbox records describe the
selected sandbox and resolved network, firewall, or tool restrictions. Records
MUST omit secrets, raw expressions, and unresolved payloads. An output's
`local_staging` records its per-output setting separately from the effective
`staging` value, allowing runtime global staging to be applied without losing
local overrides.

The following paired fragments describe one workflow. At compile time, the
global staging expression is unresolved. At runtime, `workflow.info` resolves
it to `true`, so the AGBOM reports the enabled output as staged. This is not a
claim that the output was approved or executed.

The SBOM stores the compact JSON record as a CycloneDX property value (the
`assessment` member is omitted here to focus on the posture fields):

```json
{
  "name": "gh-aw:rai-assessment",
  "value": "{\"version\":1,\"phase\":\"compile_assessment\",\"safe_outputs\":{\"state\":\"unresolved\",\"global_staging\":{\"state\":\"unresolved\"},\"outputs\":[{\"type\":\"create_issue\",\"state\":\"resolved\",\"staging\":{\"state\":\"unresolved\"},\"local_staging\":{\"state\":\"resolved\",\"value\":\"direct\"}}]},\"threat_detection\":{\"state\":\"resolved\",\"mode\":{\"state\":\"resolved\",\"value\":\"engine\"},\"reference\":{\"state\":\"resolved\",\"value\":\"gh-aw:threat-detection\"}},\"sandbox\":{\"state\":\"resolved\",\"selected\":{\"state\":\"resolved\",\"value\":\"awf\"},\"agent_runtime\":{\"state\":\"resolved\",\"value\":\"docker\"},\"network\":{\"state\":\"resolved\",\"value\":\"allowlist\"},\"tool_restrictions\":{\"state\":\"not_applicable\"},\"firewall\":{\"state\":\"resolved\",\"value\":\"enabled\"}}}"
}
```

The run-specific AGBOM carries a separate `x-gh-aw.rai` record and links it
to that exact SBOM by the same CycloneDX BOM-Link and SHA-256 recorded under
`x-gh-aw.execution`:

```json
{
  "x-gh-aw": {
    "execution": {
      "sbom_ref": "urn:cdx:12345678-1234-5234-8234-123456789abc/1#gh-aw:component:workflow",
      "sbom_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
    },
    "rai": {
      "version": 1,
      "phase": "runtime_posture",
      "safe_outputs": {
        "state": "resolved",
        "global_staging": {"state": "resolved", "value": "staged"},
        "outputs": [
          {"type": "create_issue", "state": "resolved", "staging": {"state": "resolved", "value": "staged"}, "local_staging": {"state": "resolved", "value": "direct"}}
        ]
      },
      "threat_detection": {
        "state": "resolved",
        "mode": {"state": "resolved", "value": "engine"},
        "reference": {"state": "resolved", "value": "gh-aw:threat-detection"}
      },
      "sandbox": {
        "state": "resolved",
        "selected": {"state": "resolved", "value": "awf"},
        "agent_runtime": {"state": "resolved", "value": "docker"},
        "network": {"state": "resolved", "value": "allowlist"},
        "tool_restrictions": {"state": "not_applicable"},
        "firewall": {"state": "resolved", "value": "enabled"}
      },
      "sbom": {
        "state": "resolved",
        "ref": "urn:cdx:12345678-1234-5234-8234-123456789abc/1#gh-aw:component:workflow",
        "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
      }
    }
  }
}
```

Readers MUST NOT interpret a missing RAI record or missing findings as evidence
that a control was disabled or that the workflow complies with the Standard.

## 8. Acceptance requirements

An implementation conforms to this specification when tests demonstrate that:

1. Default compilation produces no assessment metadata or companion. Compile
   JSON has no standalone assessment, including with `--sbom`.
2. `--sbom` emits the advisory findings and control posture in the companion.
   The emitted YAML differs only in SBOM metadata.
3. `--no-emit` does not write or modify a companion or lock metadata.
4. The SBOM binds the exact emitted lock bytes and can be regenerated from
   them without recompilation.
5. Statuses, evidence, limitations, and next steps follow the rules in
   Section 4, including that only a configured manual-approval gate can produce
   `present` in version 1.
6. Findings are stable in identity and ordering and do not claim overall
   compliance or certification. The runtime AGBOM does not repeat them.
