# ADR-93250: Stop reading retired adaptive routing records

**Date**: 2026-12-25\
**Status**: Accepted\
**Deciders**: SivaKesava1 (PR author)\
**Related**: PR #93250, issue #93246

## Context

An older run can have a valid quality grade and cost alongside nine diagnostic answers that the judge no longer records. Dropping the run would lose useful evidence. Keeping the answers in the session and status makes them look like current grading inputs.

The same version 3 history can also contain runs that only observed the ordinary selection. They do not show how a live routing choice performed. A reset would discard the learned incumbent but leave those rows in the log.

## Decision

Keep version 3 and read only the evidence used today. Ignore extra fields, including `unexplained_window.unverified`, while still checking the recorded runs and charges. Refuse unsupported history versions rather than guessing how to interpret them.

Status and the judge skip retired runs but retain reconciliation records that have no mode. The session and summaries keep the grade and separate limit evidence, not the old diagnostic answers. This does not change scoring, pricing or model selection.

Accept `serve`, `test` and `ordinary` receipts. Keep the live selection reasons from the pinned firewall (AWF v0.30.3), including `challenger_hopeful_clears_need` for trials. Also accept `lower_effort`, `go_down`, `go_up` and `next_model` so a later firewall release can report these decisions without a coordinated upgrade.

## Alternatives Considered

- **Keep all old fields readable.** An unused key could still block an otherwise valid history, and the session would still publish answers that no longer inform a decision.
- **Rewrite histories or start over.** Both require writes to every affected history branch. Readers can exclude retired data without migrating records or discarding learned state.

## Consequences

Existing workflows need no reset. Old rows remain subject to normal retention. A history with only retired runs reports no live runs, and a live run with old diagnostics keeps its grade and cost.

Consumers that relied on the retired fields must use the original records for historical investigations. Future selection reasons must be added to the session contract and its readers before they can appear in status.

Drafted by the Design Decision Gate and reviewed by the PR author.
