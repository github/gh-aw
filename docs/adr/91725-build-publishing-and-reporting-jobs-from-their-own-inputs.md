# ADR-91725: Build Publishing and Reporting Jobs From Their Own Inputs

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91725, issue #91715, ADR-91701 (build memory and state jobs from their own inputs)

## Context

The publishing and reporting jobs were compiler methods: code scanning SARIF upload, code coverage upload, asset publishing, single safe-output jobs, custom graders, experiment reports, structural change reports, and command failure status. Each one received the whole compiler, although most need only action versions, an App token, runner placement, and the trial repository. Testing a job such as coverage upload required a compiler (issue #91715).

Forces that constrain the design:

- Compiled jobs, permissions, conditions, and warnings must not change in any build mode (issue #91715 acceptance criteria). The PR states that generated workflows are unchanged.
- The issue excludes changes to what these jobs publish and to the activation, agent, safe output, detection, and conclusion jobs.
- App token origins were recorded as a side effect of building a job in compiler state, so later checks depended on build order.

## Decision

Each publishing and reporting job builder is a package-level function that takes only the inputs it uses:

- `jobActionRefs`, which embeds the build's action references and the federated App token pin, for pinned action versions and App token minting
- a prepared `setupResult` and `stateJobPlacement` (or `outputPlacement`) for setup steps, runner placement, and environment
- the workflow facts the job reads, passed as values (for example `trialPolicy` for the trial repository)

For assets, code scanning and failure status, the caller collects `appTokenOrigins` with the job for later validation. Coverage continues to mint without granting a wildcard exemption.

Assets are the only production caller of the single-output builder. Asset preparation selects credentials, permissions, dependencies and authorization evidence. The builder orders the prepared steps without checking the job name. Git configuration stays between credential minting and the publishing script. We retain the exported configuration fields for Go source compatibility.

## Alternatives Considered

1. **Keep compiler-bound builders (status quo).** Each job would still need a compiler to be built and tested, and origins would still be recorded as a side effect of building. This is the problem issue #91715 describes. Not chosen.
2. **Pass one shared settings object to every publishing job.** A single struct would be simpler to call, but each job would receive fields it does not use, and its dependencies would be harder to bound. The PR gives each job the inputs it uses instead. Not chosen.

## Consequences

### Positive

- Publishing and reporting jobs can be built and tested without a compiler. `TestAssetPublicationWithoutCompiler` builds the asset job from explicit inputs and checks its App token origin and step order.
- App token origins are returned with the job and recorded by the caller, rather than as a side effect of building.
- Each job's dependencies are visible in its signature, so unrelated changes, such as to prompt building, are less likely to affect these jobs.

### Negative

- The caller must prepare the job inputs and pass them explicitly.
- Equivalence of compiled output relies on the existing compile and lock-file tests, not on the new unit tests.

_Generated from PR #91725 evidence and reviewed by the PR author._
