# Assemble detection and safe outputs on the supplied graph

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-17
- **PR:** [#89542](https://github.com/github/gh-aw/pull/89542)
- **Issue:** [#89533](https://github.com/github/gh-aw/issues/89533)

## Context

The compiler builds the agent before detection and safe outputs. Conclusion
must distinguish a prerequisite of the agent from a job required only by a
handler. Reading the graph currently installed on the reusable compiler made
that distinction depend on state outside the build.

## Decision

Supply the existing graph, the build's engine binding and the workflow source
path together. Pass the activation result separately. Structural analysis and
detection use that result, not the presence of a job with a particular name.
Without activation, detection has no trusted prompt and skips the download.

Use the same engine binding for detector installation and execution, setup
metadata and the handler's protected files. Derive workflow IDs and local
source links from the same path. Keep checkout origins on the generated job
so final validation can locate its steps after assembly.

## Alternatives Considered

- Installing and restoring a graph on the host would make every exit path
  responsible for restoring the previous build.
- Copying prerequisite or prompt information into job annotations would create
  a second source of truth alongside the actual dependencies and activation result.

## Consequences

Callers must supply the build inputs explicitly. Tests can now exercise
different graphs and engine registrations on one host, including a retry
after a duplicate job error. This does not change job eligibility, artifact
trust, permissions or the final graph validation order.

Reviewed by the PR author.
