# model Package

> Resolved workflow declarations and value types shared across workflow compilation.

## Overview

`model` contains the resolved workflow and its value types. A workflow owns
declarations, not executable engine adapters; it may be edited between
compiles, and each compile reads the current settings without updating them.

The package groups source and trigger declarations, engine definitions,
permissions, tools, connectors, safe jobs, and workflow configuration. The
parent [`workflow` package specification](../README.md) covers compiler
integration.

## API areas

The central value is `Workflow`. Related exported types model source inputs,
engine/provider configuration, permission sets, runner selection, tools,
safe-output jobs, and template-capable values. Package constants provide
shared defaults and enum values used when decoding and generating workflows.

## Invariants

Values in this package are declarative data. Runtime adapters and job
construction belong to the workflow compiler and execution packages. Preserve
that boundary when adding a field or type.
