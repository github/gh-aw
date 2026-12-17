# Keep action, image and step evidence with the build

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89518](https://github.com/github/gh-aw/pull/89518)
- **Issue:** [#89511](https://github.com/github/gh-aw/issues/89511)

## Context

Two builds can use the same cached action without sharing a manifest. Previously, pin callbacks wrote to the compiler's current build. A callback retained across a retry could therefore report an image or lookup failure against the wrong workflow.

[ADR 66039](./66039-trust-compiler-generated-wildcard-app-token-steps.md) requires the compiler to remember when it intentionally omits the repository list for an explicit wildcard. The plugin path looked for the generated token step among installation steps, even though the compiler generates it separately before installation.

## Decision

Allocate a separate `pinEvidence` for each build. Bind recording callbacks to it and capture the diagnostic destination and build settings without retaining the compiler. Keep the cache, resolver and warning history shared. Combine the parsed source's unresolved actions with this build's failures only when producing results, lint inputs or the manifest.

Record wildcard intent in the job-aware token builder, including for plugin checkout. This evidence belongs to the build, not the lookup service. Each validation pass consumes at most one match per job, step ID, client ID and private key. Every step still needs explicit permission inputs.

## Alternatives Considered

Resetting fields on the compiler cannot redirect an old callback to its original build. Copying the resolver for each build would lose shared lookup results. Scanning rendered plugin steps for an ID cannot establish who generated a step.

## Consequences

Retries receive fresh inventories without changing pin selection or cache pruning. Only accepted workers contribute usage. Plugin checkouts with explicit wildcard intent now receive the same validation as other generated steps without changing the permissions emitted.

Builders that need an inventory must start a build. Standalone lint and header calls have no generated inventory. The one-use match rejects a duplicate in strict mode but does not identify a source position for identical steps.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
