# ADR-92449: Build the Maintenance Workflow as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92449, issue #92447, ADR-92419

## Context

The main maintenance generator mixed shared checkout and setup steps with handwritten YAML. It had to parse the result to put step fields in a consistent order. Even a small change to a runner label could change the meaning of the YAML.

Ledger and work queue compaction run in the same file. The ledger plan job reads untrusted data and must remain read-only. Only the apply job may commit validated changes.

## Decision

Build all jobs in the file from ordered fields and typed steps. Use the shared checkout and setup builders, lower each step before rendering it, and retain permission comments without reformatting finished steps. Keep ledger configuration in a literal block so its JSON stays readable. Other environment values keep their existing quoting.

The job builders take the settings they use. Queue telemetry takes workflow identity and resolved observability settings rather than constructing a partial workflow.

## Alternatives Considered

- Keeping templates and formatting them afterward would leave generated scripts outside the typed step checks.
- Converting compaction separately would leave two ways of building steps in the same file and require the final formatting pass until both were converted.

## Consequences

Shared setup changes now reach maintenance jobs without updating YAML copies. Job order, permissions, triggers and schedules stay the same. A seeded compile of all 384 workflows produced no changes to generated files.

The renderer must preserve the choice of block style for multiline configuration. Separate workflows still use text helpers, so changes to CLI installation and report steps must account for both representations until those workflows migrate.

Drafted by the Design Decision Gate and reviewed by the PR author.
