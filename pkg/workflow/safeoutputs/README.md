# safeoutputs Package

> Safe-output configuration, input validation, and handler behavior for generated workflows.

## Overview

`safeoutputs` defines the package-level rules for safe-output tools. It parses
handler settings, describes required fields and permissions, and provides
metadata used by the compiler to construct safe output jobs. A configured
agent-facing call is not itself a grant: authorization, staging, and runtime
execution remain separate concerns.

Use the package when adding or changing a built-in safe-output handler. Keep
the handler's configuration and field rules beside its implementation. The
parent [`workflow` package specification](../README.md) describes how the
compiler resolves targets and integrates generated jobs.

## API areas

The package includes handler implementations for issue, pull-request, review,
label, release, project, security, and workflow operations. Shared behavior is
provided by `Handler`, configuration decoding and validation helpers, field
definitions, route and staged-output constants, and authorization metadata.
Runtime handlers and agent-visible schemas are distinct; a handler is not
advertised merely because runtime support exists.

## Boundaries

Safe-output decoding and selection belong here. The compiler supplies resolved
targets and protected files, emits diagnostics, and constructs jobs. Do not
move compiler state or repository access into individual handler packages.
