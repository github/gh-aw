# ADR-91974: Return App Token Records With the Jobs That Create Them

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91974, issue #91955

## Context

The compiler records GitHub App tokens that jobs mint so the app-token permission check can tell which wildcard-repository mints are authorized. Before this change, nine call sites wrote those records onto the shared compilation state (`compileState.wildcardAppTokenSteps`) rather than onto the job that creates the token. The permission check therefore depended on a separate list updated during compilation. Two failure modes follow from that design:

- A job the compiler prepared and then omitted could still contribute its record, so it still affected the permission check.
- If a builder forgot to record a generated wildcard mint, the check still saw the step but could not distinguish it from an authored step missing a repository scope (issue #91955).

Token creation, token permissions, and the App used are not part of this decision and stay the same.

## Decision

Each job carries its own record of the App tokens its steps create (`Job.appTokens`). Step builders take an `*appTokenOrigins` destination and record minted tokens there, instead of writing to compile state. The permission check derives its origins from the jobs retained in the rendered graph (`JobManager.appTokenOrigins()`, which merges each retained job's `appTokens` and `setup.appTokens`). Only tokens in jobs that survive compilation can authorize a wildcard mint. Compile state no longer holds token records.

All 383 workflows recompiled with no lock file changes.

## Alternatives Considered

1. **Keep the shared compile-state map and remove entries when a job is omitted.** This keeps the existing call sites, but every omission path must find and undo its own entries. That is the forgetting risk the issue describes.
2. **Return `(Job, appTokenOrigins, error)` from every builder.** This is the pattern `buildCommandFailureStatusJob` and similar builders used before this change. It keeps the record next to the job value, but each caller must still merge the returned record into the job manager. A missed merge reproduces the original problem.

## Consequences

**Positive**

- A discarded job can no longer authorize a wildcard token mint, because its record is discarded with it.
- A token's record is stored with the job that creates it, so a missed registration is less likely.

**Negative**

- Builder signatures across activation, checkout, custom jobs, memory, and GitHub MCP steps gain an `*appTokenOrigins` parameter. Tests add `new(appTokenOrigins)` placeholders.
- The exported checkout helpers still return only steps. Job builders must use the internal variants that also record origins on the job.

This decision was reviewed by the PR author.
