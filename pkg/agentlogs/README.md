# agentlogs Package

> Runtime log decoders that normalize agent output into shared metrics.

## Overview

`agentlogs` decodes runtime agent logs independently of workflow compilation.
It selects a decoder by engine ID and converts supported engine log formats
into `LogMetrics`, including token and cost observations when present.

Use `Lookup` to obtain an engine decoder and `EngineIDs` to enumerate
registered engines. `ExtractJSONMetrics` and `ExtractJSONCost` handle
structured observations; `PrettifyToolName` formats tool names for reports.
Missing or unsupported fields remain absent rather than being inferred.

## Boundaries

This package parses captured log content; it does not launch agents, fetch
logs, or decide whether a workflow run succeeded. The
[`workflow` specification](../workflow/README.md) documents the compiler-side
log parser integration.
