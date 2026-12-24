# ADR-92511: Build Activation Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92511, issue #92482, ADR-92414, ADR-92419, ADR-92449

## Context

The activation job prepares each run and can post a reaction or a status comment. It also stages files for downstream jobs. Both the order of the steps and the values they pass between jobs matter.

Previously, each feature wrote YAML indentation and quoting by hand. A workflow name containing quotes or a newline should be a single environment value, not a change to the structure of a step.

## Decision

Use named action and run fields for activation feedback, skill installation and artifact staging. The job places these steps alongside existing setup and prompt steps. For example, it reserves the content insertion point before staging ambient folders, or after staging prompts when there are no ambient folders.

Use the same renderer for the corresponding restore and cleanup steps. Keep continuation evidence in the agent job immediately before upload. Leave run eligibility and credit policy unchanged.

## Alternatives Considered

- **Keep text builders and extend the allowlists.** This needs no new types, but each builder keeps its own indentation and quoting, and the allowlists keep growing.
- **Let each feature insert its steps at a fixed position.** This keeps ordering local, but the final order becomes implicit across features and is hard to review.
- **Convert every activation step, including the gating steps, in one change.** This gives one representation everywhere, but the issue excludes the steps that decide whether a workflow may run, and the change would be much larger.

## Consequences

The renderer now owns quoting and field order. The activation job always emits the runtime feature summary and artifact steps, so it needs no empty-job fallback. Until setup and prompt generation are converted, tests must account for both generated steps and legacy fragments. Recompiling all 384 workflows produced no file changes.

Drafted by the Design Decision Gate and reviewed by the PR author.
