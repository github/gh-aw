# ADR-91940: Stop Builds From Carrying the Compiler

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91940, issue #91927

## Context

Each build copied the compiler's inputs, including the file reader and caches. A cache job could reach operations unrelated to building the job. Rebuilding the same file with a different network policy could reuse domains from the previous build.

## Decision

Keep the public API, shared services and prior manifests on `Compiler`. A `resolver` reads a source file. A `compilation` names its settings, action references, engines and results without embedding either the compiler or the reader. Both phases use `operation` to bind settings, lookups and reporting to one file.

Keep domain lookups local to a build. Record the safe-update baseline before validation so an accepted worker failure preserves the same baseline as a serial failure.

## Alternatives Considered

Copying inputs and clearing selected fields would require every new field to be classified by hand. Moving job builders to separate packages would add package changes without solving the underlying lifetime problem.

## Consequences

Tests now construct a build when they need build operations. This makes the setup explicit and replaces field-name checks with behavioral tests. Job packages, generated workflows and public compiler entry points are unchanged.

Reviewed by the PR author.
