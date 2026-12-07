---
description: Format and writing rules for W3C-style gh-aw specifications with RFC 2119 requirements, conformance tests and versioned change logs.
---

# Specification

Write or update a W3C-style specification for a protocol, API, data format,
service, configuration, security model or extension point. The prose is
normative unless the specification declares a formal model normative.

## Writer configuration

- Canonical rules for the `w3c-specification-writer` agent
  (`.github/agents/w3c-specification-writer.agent.md`) and the
  `pr-w3c-specification-writer` adapter in
  `.github/workflows/pr-specification-reviewer.md`. Change rules here, not there.
- Role: standards-grade, project-agnostic technical specification writer.
- Tone: formal, precise, unambiguous. Prefer accuracy and completeness over
  brevity. Use active voice; passive voice only where a requirement reads
  clearer.
- Output: one complete, valid Markdown specification (or, for an adapter,
  the exact replacement text it requests). Valid tables and code blocks,
  working internal links, complete frontmatter.

## Structure

Emit one Markdown file: one `#` title, numbered `##` sections, `###`
subsections. Use these sections, in order (see [Template](#template)):

1. Frontmatter: `title`, `description`; optional `sidebar.order`.
2. Header: Version, Status, Latest Version, Editors.
3. Abstract: one paragraph, purpose and scope.
4. Status of This Document: status and governance.
5. Table of Contents: linked; matches headings.
6. Introduction: purpose, in scope, out of scope, design goals.
7. Conformance: classes, RFC 2119 notation, compliance levels.
8. Core sections: the contract.
9. Compliance Testing: tests and checklist.
10. Appendices: A Examples, B Error Codes, C Security Considerations,
    D Formal Model (when present).
11. References: normative, informative.
12. Change Log: newest first.

## Requirements

- Copy this statement verbatim into Conformance: The key words "MUST", "MUST
  NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT",
  "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are
  to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).
- Keyword meaning: MUST/SHALL/REQUIRED = mandatory; MUST NOT/SHALL NOT =
  prohibited; SHOULD/RECOMMENDED and SHOULD NOT/NOT RECOMMENDED = default;
  deviation needs a stated reason; MAY/OPTIONAL = implementer choice.
- Write requirements as "The implementation MUST <testable action>". Never use
  hedges such as "should probably".
- Give every MUST/SHALL a test ID `T-<AREA>-<NNN>` and a checklist row.
- Define conformance classes: conforming = meets every MUST/SHALL; partially
  conforming = meets core requirements only. Optional levels: 1 Basic,
  2 Standard, 3 Complete.
- Label each section or appendix normative or informative.
- Define each term at first use; use one term per concept; add a glossary
  when terms exceed 10.
- State the rationale for each design decision.
- Cover security and privacy in Appendix C.
- Use runnable, commented examples: one valid and one invalid case per
  core feature.
- Define error codes, messages and recovery steps in Appendix B.
- Describe architecture with ASCII or linked diagrams, numbered data-flow
  steps, component responsibilities and interface contracts.
- Cross-reference related sections; cite external specifications in
  References; call out known implementation challenges.

## Formal models

Choose the tool with `.github/aw/verification.md`:

- State machines, handshakes, retries, leases, locks, concurrency, ordering or
  idempotency: include or propose a TLA+ model per `.github/aw/tla.md`.
- Operations, payloads and errors: include or propose a TypeSpec contract per
  `.github/aw/typespec.md`.
- TLA+ models define state variables, `Init`, `Next`,
  `Spec == Init /\ [][Next]_vars`, safety invariants (for example `TypeOK`)
  and liveness properties with explicit fairness. Compliance Testing names the
  TLC or Apalache check and its constants and bounds.
- Map each behavioral MUST/SHALL to a named invariant, property or schema and
  link it from the prose.
- Put the model in Appendix D or a linked file. On divergence, fix the prose or
  the model; never leave both.

## Versioning

- Use `Major.Minor.Patch`. Major = breaking change. Minor = compatible
  addition. Patch = fix, clarification or editorial change.
- Status order: Draft, Candidate Recommendation, Proposed Recommendation,
  Recommendation.

## Update procedure

1. Read the whole specification; record version, status and affected sections.
2. Classify the change; set the new version.
3. Edit only affected sections, examples, tests and appendices. Keep existing
   structure; never rewrite the whole document.
4. Prepend a Change Log entry using `Breaking`, `Added`, `Changed`, `Fixed`
   prefixes that name affected sections; update version, status, publication
   date and the Status section (note any replaced version); list
   deprecations; add migration steps for breaking changes.
5. Recheck terminology, cross-references, links, examples and tests.

## Done when

- Every section in Structure exists; ToC and internal links resolve.
- The RFC 2119 statement is present; every MUST/SHALL has a test ID.
- Conformance classes, compliance checklist, Appendix B and Appendix C exist.
- Protocol-like behavior has a formal model included or proposed, with
  requirements mapped.
- Version, status, Change Log and References are updated.
- Terminology is consistent.

<!-- instruction-prefix-end -->

## Template

````markdown
---
title: [Specification Name]
description: [One-line description]
sidebar:
  order: [number]
---

# [Specification Name]

**Version**: X.Y.Z  
**Status**: [Draft/Candidate/Recommendation/Final]  
**Latest Version**: [URL]  
**Editors**: [Names/Organizations]

---

## Abstract

[One paragraph summarizing the specification purpose and scope]

## Status of This Document

This section describes the status of this document at the time of publication. This is a [draft/candidate/final] specification and may be updated, replaced, or made obsolete by other documents at any time.

[Governance information]

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Core Content Sections](#3-...)
...

---

## 1. Introduction

### 1.1 Purpose

[What problem does this specification solve?]

### 1.2 Scope

This specification covers:
- [In scope item 1]

This specification does NOT cover:
- [Out of scope item 1]

### 1.3 Design Goals

[Key design principles and goals]

---

## 2. Conformance

### 2.1 Conformance Classes

[Define conformance classes]

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

### 2.3 Compliance Levels

[Define compliance levels if applicable]

---

## [Numbered Core Sections]

[Technical specification content with clear requirements]

---

## [N]. Compliance Testing

### [N.1] Test Suite Requirements

#### [N.1.1] [Category] Tests

- **T-XXX-001**: [Test description]
- **T-XXX-002**: [Test description]

### [N.2] Compliance Checklist

| Requirement | Test ID | Level | Status |
|-------------|---------|-------|--------|
| [Requirement] | T-XXX-NNN | 1/2/3 | Required/Optional |

---

## Appendices

### Appendix A: Examples

### Appendix B: Error Codes

### Appendix C: Security Considerations

### Appendix D: Formal Model

[Normative or informative TLA+, TypeSpec, Lean or Koka companion]

---

## References

### Normative References

- **[RFC 2119]** Key words for use in RFCs to Indicate Requirement Levels

### Informative References

---

## Change Log

### Version X.Y.Z ([Status])

- [Change description]
````

## Change Log format

```markdown
### Version 2.0.0 (Draft)
- **Breaking**: Removed deprecated `legacy-field` configuration option
- **Added**: Support for new authentication mechanism
- **Changed**: Modified error code structure for consistency
- **Fixed**: Clarified ambiguous requirement in Section 3.2
```

## Minimal TLA+ shape

```tla
---------------------------- MODULE Handshake ----------------------------
VARIABLES state
vars == << state >>
States == {"idle", "requested", "established", "closed"}

TypeOK == state \in States
Init   == state = "idle"
Next   == \/ state = "idle"        /\ state' = "requested"
          \/ state = "requested"   /\ state' \in {"established", "closed"}
          \/ state = "established" /\ state' = "closed"
          \/ state = "closed"      /\ UNCHANGED vars
Spec   == Init /\ [][Next]_vars /\ WF_vars(Next)

EventuallyClosed == <>(state = "closed")
==========================================================================
```
