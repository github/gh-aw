# protocol Package

> Versioned wire schema and validation for the Git-backed work queue.

## Overview

`protocol` defines the serialized queue records and operations exchanged by
producers, workers, and repository tooling. It contains the schema version,
payload limits, record shapes, field rules, and validators used to reject
malformed or unsupported queue data.

The package is a protocol boundary: callers perform repository I/O and queue
state transitions, while this package describes and validates their data.
See the parent [`workqueue` specification](../README.md) for queue behavior.

## Compatibility

`Version` identifies the current wire format. Schema changes must keep the
record definitions, generated schema, field validation, and compatibility
guidance in sync. `PayloadBytes` and the exported shape definitions constrain
serialized data; validation failures must not be interpreted as valid queue
state.
