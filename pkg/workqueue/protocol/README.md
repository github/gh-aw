# Work Queue Protocol

This package defines the Work Queue v6 wire contract and validates, constructs,
and replays its ledger records. The queue projection is derived by replaying
the ledger in order; it is not an independent source of authority. The
generated wire types and limits come from `specs/work-queue/protocol.tsp`.

## Public API

- `DecodeStrict` rejects invalid UTF-8, duplicate keys, non-integer numbers,
  trailing content, and inputs exceeding the protocol's structural limits.
  `Canonical` and `CanonicalValue` produce canonical JSON; `HashBytes` and
  `NodeID` derive identifiers.
- `NewRequest` validates a request and binds its ID to its actor, kind, and
  parameters. `BuildCommit` constructs a chained commit.
- `ReplayLedger`, `Replay`, and `ReplayValues` validate ledger records and
  derive a `Projection`. `ErrorCode` exposes protocol error codes.

Validation constrains record fields, request and operation kinds, actor roles,
and their permitted combinations. Replay also checks repository identity and
ledger consistency. Resource validation requires HTTPS and the configured
GitHub host.

## Trust boundary

The publishing job supplies the actor context. The protocol relies on write
access to the queue branch as its authority; replay does not independently
authenticate the actor. Callers must protect that branch and provide trusted
job context.
