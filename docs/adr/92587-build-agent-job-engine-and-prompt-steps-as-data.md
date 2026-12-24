# ADR-92587: Build agent job engine and prompt steps as data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92587, issue #92564, ADR-92511

## Context

The agent job combines generated steps with author steps before and after the
agent. Writing YAML during assembly makes ordering hard to check and can
change whitespace in prompts or shell scripts.

## Decision

Build prompt creation, execution evidence, sample replay and result collection
steps from fields. Insert them at named positions and render them after the
job is assembled. Keep author and external engine mappings intact. Check the
rendered prompt against its intended content before emitting the workflow.

## Alternatives considered

Text markers would still require searching YAML. Converting every script at
once would resolve runner temporary paths before Windows rewrites the setup
directory, changing existing lock files.

## Consequences

The converted steps share the renderer and no longer need their previous
linter exceptions. Error detection, log parsing, script summaries, secret
redaction and recovery validation retain their existing emitters until the
Windows path transformation can operate on finished steps.

Reviewed by the PR author.
