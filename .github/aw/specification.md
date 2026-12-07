---
description: Format and writing rules for W3C-style gh-aw specifications with RFC 2119 requirements, conformance tests and versioned change logs.
---

# Specification

Write and update formal, project-agnostic specifications in W3C style.
Use for protocol, API, data-format, service, configuration, security and
extension contracts. Use `.github/aw/verification.md` to choose machine-checked
companions (TypeSpec, Lean, TLA+, Koka); the prose stays normative unless the
specification explicitly says otherwise.

## Required structure

Emit complete Markdown with one `#` title, numbered `##` main sections and
`###` subsections, in this order (template below):

1. Frontmatter: `title`, `description`, optional `sidebar.order`.
2. Header block: Version, Status, Latest Version, Editors.
3. Abstract: one paragraph on purpose and scope.
4. Status of This Document: publication status and governance.
5. Table of Contents: numbered, linked, matching headings.
6. Introduction: purpose, in/out of scope, design goals.
7. Conformance: classes, RFC 2119 notation, compliance levels.
8. Core sections: the technical contract.
9. Compliance Testing: test IDs and checklist.
10. Appendices: examples, error codes, security considerations, formal model.
11. References: normative and informative.
12. Change Log: newest first.

## Requirements

- Include verbatim: "The key words "MUST", "MUST NOT", "REQUIRED", "SHALL",
  "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY",
  and "OPTIONAL" in this document are to be interpreted as described in
  [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt)."
- MUST/SHALL/REQUIRED: absolute requirement. MUST NOT/SHALL NOT: absolute
  prohibition. SHOULD/RECOMMENDED and SHOULD NOT/NOT RECOMMENDED: deviation
  needs understood reasons. MAY/OPTIONAL: implementer discretion.
- Address implementers: "The implementation MUST validate all configuration
  fields before startup." Never "should probably".
- Every MUST/SHALL is testable and has a test ID `T-<AREA>-<NNN>`.
- Conformance classes: conforming (all MUST/SHALL), partially conforming
  (core only); optional Level 1 Basic, Level 2 Standard, Level 3 Complete.
- Separate normative from informative content; mark appendices explicitly.
- Define terms on first use; keep terminology consistent; add a glossary when
  needed. Give rationale for design decisions.
- Address security and privacy considerations.

## Formal companions

- Protocol-like behavior (state machines, handshakes, retries, leases, locks,
  concurrency, ordering, idempotency): suggest or include a TLA+ model per
  `.github/aw/tla.md`. Map each behavioral MUST/SHALL to a named invariant or
  temporal property and cross-reference it from the prose.
- API surfaces and message formats: suggest a TypeSpec contract per
  `.github/aw/typespec.md`, emitting OpenAPI 3 or JSON Schema.
- Place models in an appendix ("Appendix D: Formal Model") or a linked file,
  marked normative or informative. Resolve prose/model divergence by fixing one.

## Versioning

Use semantic versioning `Major.Minor.Patch`:

- Major: breaking or incompatible changes.
- Minor: backward-compatible additions or new optional features.
- Patch: fixes, clarifications, editorial changes.

Status progresses Draft, Candidate Recommendation, Proposed Recommendation,
Recommendation/Final.

## Update an existing specification

1. Read it fully; note version, status and affected sections.
2. Classify the change; compute the new version; plan compatibility.
3. Edit only affected sections, examples, tests and appendices; preserve
   existing structure instead of rewriting the document.
4. Add a Change Log entry at the top, update version, status and date, note
   deprecations and give migration guidance for breaking changes.
5. Recheck terminology, cross-references, links and examples.

## Quality gate

Before finishing, confirm every item holds:

- All template sections present; ToC matches headings; internal links work.
- Version and status stated; Abstract matches content.
- RFC 2119 statement present; keywords used correctly; requirements testable.
- Conformance classes defined; compliance tests and checklist present.
- Examples complete and correct; security considerations addressed.
- Protocol-like behavior has a suggested or included formal model with
  requirements mapped to properties.
- Change Log and References updated.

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

## Writing guidance

- Prefer active voice; use passive voice for requirements when clearer.
- Prioritize accuracy and completeness over brevity, in a formal yet
  accessible tone.
- Use tables for structured data and ASCII or linked diagrams for
  architecture; explain data flow with numbered steps; define component
  responsibilities, interfaces and contracts.
- Give runnable, realistic examples covering simple, complex, correct and
  incorrect usage, annotated with comments.
- Define error codes, message requirements and recovery procedures, with
  examples in an appendix.
- Reference external specifications precisely and anticipate implementation
  challenges.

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
