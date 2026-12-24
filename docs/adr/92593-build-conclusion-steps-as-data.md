# ADR-92593: Build Conclusion Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92593, issue #92586

## Context

The conclusion job collects results from almost every other job. Its remaining handwritten steps mixed reporting decisions with YAML indentation and quoting. For example, a reviewer had to compare two blocks of YAML to tell how a usage upload differed from its retry.

## Decision

Build the pre-agent audit, detection notices, metadata restoration, usage collection and uploads as run or action steps. Pass ordered environment values, including grader manifest chunks, to the shared renderer. Reporting helpers that only read safe outputs receive those settings rather than the whole workflow.

Both usage uploads use one evidence list. Only the retry overwrites an existing artifact, and it still waits for the first attempt to fail.

## Alternatives Considered

Adding escaping helpers would leave each builder responsible for YAML structure. Converting unrelated jobs in the same change would make it harder to isolate changes in generated workflows.

## Consequences

The converted steps no longer need text-builder exceptions. The isolated custom-grader job still consumes text, so it formats the same manifest entries separately. Recompilation must preserve lock files byte for byte, including report wording, conditions and evidence paths.

Drafted by the Design Decision Gate and reviewed by the PR author.
