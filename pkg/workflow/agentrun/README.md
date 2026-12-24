# agentrun Package

> Read-only projections of resolved workflows into execution inputs.

## Overview

`agentrun` projects resolved workflows into inputs consumed by engine and
feature execution code. Constructors such as `NewMain`, `NewDetection`, and
`NewEvalsEngine` select the relevant settings and package them into
`EngineRun` without mutating the source workflow.

Additional input types describe grader jobs, decisions, and detection
options. This layer translates declarative model values; it does not parse
workflow files or construct GitHub Actions job YAML. See the parent
[`workflow` package specification](../README.md) for compiler integration.
